package automations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Errors.
var (
	ErrNotFound = errors.New("automations: not found")
	// ErrChanged means somebody else has saved the rule since it was read.
	ErrChanged = errors.New("automations: changed by somebody else")
)

// InvalidError says what is wrong with a rule, for a form to show in place.
type InvalidError struct {
	// Where is "name", "event", "wait", "rules" (too many),
	// "conditions.0" or "actions.0.<parameter>".
	Where string
	// Code is "missing", "unknown", "value" or "too_many".
	Code string
}

func (e *InvalidError) Error() string { return "automations: " + e.Where + ": " + e.Code }

// Why a rule is paused.
const (
	PausedManual = "manual"
	PausedLimit  = "limit" // it ran more often than max_per_hour
)

// Action is one thing a rule does.
type Action struct {
	Type   string            `json:"type"`
	Params map[string]string `json:"params,omitempty"`
}

// Rule is what to do when something happens.
type Rule struct {
	ID, Name string
	// Event is an EventType's id.
	Event      string
	Conditions []Condition // all must match
	// Wait is how long after the event the actions run. Conditions are
	// checked again then.
	Wait    time.Duration
	Actions []Action
	// Owner is the user who saved it last; it runs with their rights.
	Owner   string
	Enabled bool
	// Paused says why it isn't enabled.
	Paused           string
	Version          int64
	Created, Updated time.Time
}

// check tidies r and reports what is wrong with it.
func (a *Automations) check(ctx context.Context, r *Rule) error {
	r.Name = strings.Join(strings.Fields(r.Name), " ")
	if r.Name == "" || len(r.Name) > 200 {
		return &InvalidError{"name", "missing"}
	}
	e := a.event(r.Event)
	if e == nil {
		return &InvalidError{"event", "unknown"}
	}
	subject := a.subject(e.Subject)
	if r.Wait < 0 || r.Wait > MaxWait {
		return &InvalidError{"wait", "value"}
	}
	if len(r.Conditions) > MaxConditions {
		return &InvalidError{"conditions", "too_many"}
	}
	for i, c := range r.Conditions {
		where := "conditions." + strconv.Itoa(i)
		f := subject.field(c.Field)
		if f == nil || !slices.Contains(f.Kind.Ops(), c.Op) {
			return &InvalidError{where, "unknown"}
		}
		if c.Op == Empty || c.Op == NotEmpty {
			r.Conditions[i].Value = ""
			continue
		}
		if c.Value == "" {
			return &InvalidError{where, "missing"}
		}
		if ok, err := f.valid(ctx, c.Value); err != nil {
			return err
		} else if !ok {
			return &InvalidError{where, "value"}
		}
	}
	if len(r.Actions) == 0 {
		return &InvalidError{"actions", "missing"}
	}
	if len(r.Actions) > MaxActions {
		return &InvalidError{"actions", "too_many"}
	}
	for i := range r.Actions {
		if err := a.checkAction(ctx, *subject, &r.Actions[i], "actions."+strconv.Itoa(i)); err != nil {
			return err
		}
	}
	return nil
}

func (a *Automations) checkAction(ctx context.Context, s Subject, x *Action, where string) error {
	t := a.action(x.Type)
	if t == nil || (len(t.Subjects) > 0 && !slices.Contains(t.Subjects, s.ID)) {
		return &InvalidError{where, "unknown"}
	}
	params := map[string]string{}
	for _, p := range t.Params {
		v := strings.TrimSpace(x.Params[p.ID])
		switch {
		case v == "" && p.Required:
			return &InvalidError{where + "." + p.ID, "missing"}
		case v == "":
			continue
		case len(v) > 20_000:
			return &InvalidError{where + "." + p.ID, "value"}
		}
		// "{owner}" stands for the record's value, if it is the same kind.
		if name, ok := strings.CutPrefix(v, "{"); ok && p.Kind != Text {
			f := s.field(strings.TrimSuffix(name, "}"))
			if f == nil || f.Kind != p.Kind {
				return &InvalidError{where + "." + p.ID, "value"}
			}
		} else if ok, err := p.valid(ctx, v); err != nil {
			return err
		} else if !ok {
			return &InvalidError{where + "." + p.ID, "value"}
		}
		params[p.ID] = v
	}
	x.Params = params // what the action doesn't know is dropped
	return nil
}

// Save adds a rule, or changes the one with r.ID if r.Version is still the
// current one. owner is the user whose rights it runs with from now on.
// Whether they may make rules is the caller's question. Errors for a form
// are *InvalidError.
func (a *Automations) Save(ctx context.Context, r Rule, owner string) (Rule, error) {
	if err := a.check(ctx, &r); err != nil {
		return Rule{}, err
	}
	if owner == "" {
		return Rule{}, errors.New("automations: a rule needs an owner")
	}
	conditions, err := json.Marshal(r.Conditions)
	if err != nil {
		return Rule{}, err
	}
	actions, err := json.Marshal(r.Actions)
	if err != nil {
		return Rule{}, err
	}
	now := a.now()
	r.Owner, r.Updated, r.Paused = owner, now, ""
	if !r.Enabled {
		r.Paused = PausedManual
	}
	err = a.db.Tx(ctx, func(tx *sql.Tx) error {
		if r.ID == "" {
			var n int
			if err := tx.QueryRowContext(ctx, a.q(`SELECT COUNT(*) FROM tegel_automation_rules WHERE tenant_id = $1`), tenantOf(ctx)).Scan(&n); err != nil {
				return err
			}
			if n >= MaxRules {
				return &InvalidError{"rules", "too_many"}
			}
			r.ID, r.Version, r.Created = newID("rule_"), 1, now
			_, err := tx.ExecContext(ctx, a.q(`INSERT INTO tegel_automation_rules (tenant_id, id, name, event, conditions, wait_ms, actions, owner_id, enabled, paused, version, created_ms, updated_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 1, $11, $11)`),
				tenantOf(ctx), r.ID, r.Name, r.Event, string(conditions), r.Wait.Milliseconds(), string(actions), r.Owner, flag(r.Enabled), r.Paused, now.UnixMilli())
			return err
		}
		old, err := a.rule(ctx, tx, r.ID)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, a.q(`UPDATE tegel_automation_rules SET name = $1, event = $2, conditions = $3, wait_ms = $4, actions = $5, owner_id = $6, enabled = $7, paused = $8, version = version + 1, updated_ms = $9
WHERE tenant_id = $10 AND id = $11 AND version = $12`),
			r.Name, r.Event, string(conditions), r.Wait.Milliseconds(), string(actions), r.Owner, flag(r.Enabled), r.Paused, now.UnixMilli(), tenantOf(ctx), r.ID, r.Version)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrChanged
		}
		r.Version, r.Created = r.Version+1, old.Created
		switch {
		case !r.Enabled:
			return a.stopWaiting(ctx, tx, r.ID, ReasonPaused)
		case r.Event != old.Event:
			return a.stopWaiting(ctx, tx, r.ID, ReasonChanged)
		}
		return nil
	})
	if err != nil {
		return Rule{}, err
	}
	return r, nil
}

// Switch turns a rule on or off. On is like saving it: the rule is checked,
// and runs with owner's rights. Off always works, and ends waiting runs.
func (a *Automations) Switch(ctx context.Context, id string, on bool, owner string) error {
	r, err := a.Rule(ctx, id)
	if err != nil {
		return err
	}
	if on {
		r.Enabled = true
		_, err = a.Save(ctx, r, owner)
		return err
	}
	return a.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, a.q(`UPDATE tegel_automation_rules SET enabled = 0, paused = 'manual', version = version + 1, updated_ms = $1 WHERE tenant_id = $2 AND id = $3`),
			a.now().UnixMilli(), tenantOf(ctx), id); err != nil {
			return err
		}
		return a.stopWaiting(ctx, tx, id, ReasonPaused)
	})
}

// Delete removes a rule and ends its waiting runs. The log keeps what it
// has done.
func (a *Automations) Delete(ctx context.Context, id string) error {
	return a.db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, a.q(`DELETE FROM tegel_automation_rules WHERE tenant_id = $1 AND id = $2`), tenantOf(ctx), id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		return a.stopWaiting(ctx, tx, id, ReasonDeleted)
	})
}

func (a *Automations) stopWaiting(ctx context.Context, tx *sql.Tx, rule, reason string) error {
	_, err := tx.ExecContext(ctx, a.q(`UPDATE tegel_automation_runs SET status = 'stopped', reason = $1, finished_ms = $2
WHERE tenant_id = $3 AND rule_id = $4 AND status = 'waiting'`), reason, a.now().UnixMilli(), tenantOf(ctx), rule)
	return err
}

const ruleColumns = `id, name, event, conditions, wait_ms, actions, owner_id, enabled, paused, version, created_ms, updated_ms`

func (a *Automations) scanRules(ctx context.Context, q querier, where string, args ...any) ([]Rule, error) {
	rows, err := q.QueryContext(ctx, a.q(`SELECT `+ruleColumns+` FROM tegel_automation_rules WHERE tenant_id = $1 `+where), append([]any{tenantOf(ctx)}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("automations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Rule
	for rows.Next() {
		var r Rule
		var conditions, actions string
		var wait, created, updated int64
		var enabled int
		if err := rows.Scan(&r.ID, &r.Name, &r.Event, &conditions, &wait, &actions, &r.Owner, &enabled, &r.Paused, &r.Version, &created, &updated); err != nil {
			return nil, fmt.Errorf("automations: %w", err)
		}
		if err := errors.Join(json.Unmarshal([]byte(conditions), &r.Conditions), json.Unmarshal([]byte(actions), &r.Actions)); err != nil {
			return nil, fmt.Errorf("automations: rule %s: %w", r.ID, err)
		}
		r.Wait, r.Enabled = time.Duration(wait)*time.Millisecond, enabled != 0
		r.Created, r.Updated = time.UnixMilli(created), time.UnixMilli(updated)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (a *Automations) rule(ctx context.Context, q querier, id string) (Rule, error) {
	list, err := a.scanRules(ctx, q, `AND id = $2`, id)
	if err != nil {
		return Rule{}, err
	}
	if len(list) == 0 {
		return Rule{}, ErrNotFound
	}
	return list[0], nil
}

// Rules lists the tenant's rules by name.
func (a *Automations) Rules(ctx context.Context) ([]Rule, error) {
	return a.scanRules(ctx, a.db, `ORDER BY LOWER(name), id`)
}

// Rule returns one rule.
func (a *Automations) Rule(ctx context.Context, id string) (Rule, error) {
	return a.rule(ctx, a.db, id)
}

func flag(b bool) int {
	if b {
		return 1
	}
	return 0
}
