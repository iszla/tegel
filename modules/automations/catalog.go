package automations

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Kind is what sort of value a field or parameter holds. It decides which
// conditions make sense and what a form shows.
type Kind string

// Kinds.
const (
	Text   Kind = "text"
	Number Kind = "number"
	Money  Kind = "money" // in the currency's smallest unit
	Choice Kind = "choice"
	Person Kind = "person" // a user id
	Date   Kind = "date"   // 2026-12-31
)

// Item is one value of a Choice.
type Item struct{ ID, Name string }

// Field is something a record has, or a parameter of an action.
type Field struct {
	// ID is used in rules and, in braces, in texts: {name}.
	ID string
	// Label is passed on to the screens as it is: a text or a text's id.
	Label string
	Kind  Kind
	// Ref is what the record's value is called where a parameter is chosen:
	// "whoever is responsible". Passed on like Label.
	Ref string
	// Options are the values of a Choice, in the tenant of ctx. Names are
	// for the person in ctx, not ids of texts.
	Options func(ctx context.Context) ([]Item, error)
	// Required is for parameters.
	Required bool
	// Long is for texts of several lines.
	Long bool
}

// Subject is a sort of record that events are about: a deal, a task.
type Subject struct {
	ID, Label string
	Fields    []Field
	// About are other subjects these records belong to: a deal is about a
	// customer. Actions for those work here too, if Load gives their ids,
	// as "customer_id".
	About []string
	// Load returns a record's values now, or nil when it is gone. It runs
	// with the rights of the rule's owner.
	Load func(ctx context.Context, id string) (Values, error)
}

// Values are a record's values by field id: string, int, int64 or, where a
// field has several, []string. A missing one counts as empty.
type Values map[string]any

// Shown is a value that looks different in a text: 500000 and "5 000 kr", a
// user's id and their name. Subject.Load returns these for amounts, choices
// and people; events don't need them.
type Shown struct {
	Value any
	Text  string
}

func (v Values) list(field string) []string {
	var out []string
	value := v[field]
	if s, ok := value.(Shown); ok {
		value = s.Value
	}
	switch x := value.(type) {
	case nil:
	case []string:
		out = x
	default:
		out = []string{fmt.Sprint(x)}
	}
	return slices.DeleteFunc(slices.Clone(out), func(s string) bool { return s == "" })
}

func (v Values) text(field string) string {
	if s, ok := v[field].(Shown); ok {
		return s.Text
	}
	return strings.Join(v.list(field), ", ")
}

// EventType is something that can happen to a subject's records.
type EventType struct {
	ID, Label string
	// Subject is the id of a registered Subject.
	Subject string
	// Perm is what a rule's owner needs on the event's scope.
	Perm string
}

// Call is one action to carry out.
type Call struct {
	RuleID, RuleName string
	// Key is the same when an action is repeated after a failure.
	Key string
	// Subject and Record are what the event was about, and Values the
	// record's values now.
	Subject, Record string
	Values          Values
	// Params are filled in: {name} has become the record's name.
	Params map[string]string
	// Perm and Scope are what somebody needs to be told about the record.
	Perm, Scope string
}

// ID is the id of the record of a subject that the call is about: the
// event's own, or one it belongs to (Subject.About). "" when there is none.
func (c Call) ID(subject string) string {
	if c.Subject == subject {
		return c.Record
	}
	return strings.Join(c.Values.list(subject+"_id"), "")
}

// ActionType is something a rule can do.
type ActionType struct {
	ID, Label string
	// Subjects it works on, also through About; none means any.
	Subjects []string
	Params   []Field
	// Run does it, with the rights of the rule's owner in ctx. Pass ctx on
	// to whatever raises events, so that rules can't go in circles. Return
	// Refuse(...) for what can't succeed; anything else is tried again. It
	// may run twice if the service stops in the middle.
	Run func(ctx context.Context, c Call) error
}

// Kit is what one part of the service brings.
type Kit struct {
	Subjects []Subject
	Events   []EventType
	Actions  []ActionType
}

// Register adds a kit's subjects, events and actions. Call it while
// constructing, after the kits whose subjects it uses.
func (a *Automations) Register(k Kit) {
	fail := func(format string, args ...any) { a.app.AddError(fmt.Errorf("automations: "+format, args...)) }
	for _, s := range k.Subjects {
		if s.ID == "" || s.Load == nil || a.subject(s.ID) != nil {
			fail("subject %q needs an id of its own and Load", s.ID)
			continue
		}
		a.catalog.Subjects = append(a.catalog.Subjects, s)
	}
	for _, e := range k.Events {
		if e.ID == "" || e.Perm == "" || a.subject(e.Subject) == nil || a.event(e.ID) != nil {
			fail("event %q needs an id of its own, a permission and a registered subject", e.ID)
			continue
		}
		a.catalog.Events = append(a.catalog.Events, e)
	}
	for _, x := range k.Actions {
		if x.ID == "" || x.Run == nil || a.action(x.ID) != nil {
			fail("action %q needs an id of its own and Run", x.ID)
			continue
		}
		a.catalog.Actions = append(a.catalog.Actions, x)
	}
}

// Catalog is everything registered, for a form.
func (a *Automations) Catalog() Kit { return a.catalog }

func find[T any](list []T, ok func(T) bool) *T {
	if i := slices.IndexFunc(list, ok); i >= 0 {
		return &list[i]
	}
	return nil
}

func (a *Automations) subject(id string) *Subject {
	return find(a.catalog.Subjects, func(s Subject) bool { return s.ID == id })
}

func (a *Automations) event(id string) *EventType {
	return find(a.catalog.Events, func(e EventType) bool { return e.ID == id })
}

func (a *Automations) action(id string) *ActionType {
	return find(a.catalog.Actions, func(x ActionType) bool { return x.ID == id })
}

// allows reports whether an action can be used for s.
func (s Subject) allows(x ActionType) bool {
	return len(x.Subjects) == 0 || slices.Contains(x.Subjects, s.ID) || slices.ContainsFunc(s.About, func(id string) bool { return slices.Contains(x.Subjects, id) })
}

func (s Subject) field(id string) *Field {
	return find(s.Fields, func(f Field) bool { return f.ID == id })
}

// Op is how a condition compares.
type Op string

// Ops. Is and IsNot look at all values of a field that has several.
const (
	Is       Op = "is"
	IsNot    Op = "is_not"
	Over     Op = "over"
	Under    Op = "under"
	Contains Op = "contains"
	Empty    Op = "empty"
	NotEmpty Op = "not_empty"
)

// Ops are the comparisons that fit a kind.
func (k Kind) Ops() []Op {
	switch k {
	case Number, Money:
		return []Op{Is, IsNot, Over, Under, Empty, NotEmpty}
	case Text:
		return []Op{Is, IsNot, Contains, Empty, NotEmpty}
	case Date:
		return []Op{Is, Over, Under, Empty, NotEmpty}
	default:
		return []Op{Is, IsNot, Empty, NotEmpty}
	}
}

// Condition compares a field of the record.
type Condition struct {
	Field string `json:"field"`
	Op    Op     `json:"op"`
	Value string `json:"value,omitempty"`
}

func (c Condition) matches(kind Kind, v Values) bool {
	have := v.list(c.Field)
	switch c.Op {
	case Empty:
		return len(have) == 0
	case NotEmpty:
		return len(have) > 0
	case IsNot:
		return !Condition{c.Field, Is, c.Value}.matches(kind, v)
	case Contains:
		return slices.ContainsFunc(have, func(s string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(c.Value)) })
	case Is:
		return slices.ContainsFunc(have, func(s string) bool { return compare(kind, s, c.Value) == 0 })
	case Over:
		return slices.ContainsFunc(have, func(s string) bool { return compare(kind, s, c.Value) == 1 })
	case Under:
		return slices.ContainsFunc(have, func(s string) bool { return compare(kind, s, c.Value) == -1 })
	}
	return false
}

// compare is -1, 0 or 1, or 2 for what can't be compared.
func compare(kind Kind, x, y string) int {
	switch kind {
	case Number, Money:
		n, errN := strconv.ParseFloat(x, 64)
		m, errM := strconv.ParseFloat(y, 64)
		if errN != nil || errM != nil {
			return 2
		}
		return cmp.Compare(n, m)
	case Text:
		return cmp.Compare(strings.ToLower(x), strings.ToLower(y))
	default:
		return cmp.Compare(x, y)
	}
}

// matches reports whether all conditions hold. A condition on a field that
// is no longer registered never does.
func (s Subject) matches(conditions []Condition, v Values) bool {
	for _, c := range conditions {
		f := s.field(c.Field)
		if f == nil || !c.matches(f.Kind, v) {
			return false
		}
	}
	return true
}

// fill replaces {field} with the record's values. Braces around anything
// else stay.
func (s Subject) fill(text string, v Values) string {
	var pairs []string
	for _, f := range s.Fields {
		pairs = append(pairs, "{"+f.ID+"}", v.text(f.ID))
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// params are an action's parameters for one record: texts filled in, and
// "{owner}" replaced with the value itself.
func (s Subject) params(t ActionType, x Action, v Values) map[string]string {
	out := map[string]string{}
	for _, p := range t.Params {
		value, ok := x.Params[p.ID]
		if !ok {
			continue
		}
		if p.Kind == Text {
			value = s.fill(value, v)
		} else if f := s.field(strings.Trim(value, "{}")); f != nil && strings.HasPrefix(value, "{") {
			value = strings.Join(v.list(f.ID), ",")
		}
		out[p.ID] = value
	}
	return out
}

// valid checks one value for a field in the tenant of ctx.
func (f Field) valid(ctx context.Context, value string) (bool, error) {
	switch f.Kind {
	case Number, Money:
		_, err := strconv.ParseFloat(value, 64)
		return err == nil, nil
	case Date:
		_, err := time.Parse(time.DateOnly, value)
		return err == nil, nil
	case Choice:
		if f.Options == nil {
			return true, nil
		}
		options, err := f.Options(ctx)
		return slices.ContainsFunc(options, func(o Item) bool { return o.ID == value }), err
	default:
		return true, nil
	}
}

type refusal struct{ err error }

func (r refusal) Error() string { return r.err.Error() }
func (r refusal) Unwrap() error { return r.err }

// Refuse marks err as final: the run fails without another try, and err's
// text is shown in the run log.
func Refuse(err error) error {
	if err == nil {
		return nil
	}
	return refusal{err}
}

func refused(err error) bool {
	_, ok := errors.AsType[refusal](err)
	return ok
}
