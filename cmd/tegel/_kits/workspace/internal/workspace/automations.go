package workspace

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/inbox"
)

// Automation is what a kit adds to the automations (ADR-0025).
type Automation struct {
	// Kit has the events, their records and the actions. Labels and refs
	// are ids of the server's texts.
	automations.Kit
	// Records finds titles and pages of records, by subject, as the caller
	// may see them. What is missing is gone.
	Records map[string]func(ctx context.Context, ids []string) (map[string]Hit, error)
	// Ideas are automations to start from.
	Ideas []Idea
}

// Idea is an automation to start from.
type Idea struct {
	Name, About string // ids of texts
	// Rule fills in the form, with texts in the reader's language. Leave
	// what the person must choose empty.
	Rule func(ctx context.Context, texts *i18n.Printer) (automations.Rule, error)
}

// Kinds of notifications.
const (
	kindProblem = "workspace.automation_problem"
	kindMessage = "workspace.automation_message"
)

// actionNotify is the workspace's own action.
const actionNotify = "workspace.notify"

// Automate adds a kit's part to the automations. Call it from the kit's
// New. Without Deps.Rules it does nothing.
//
// An action answers like any of the kit's functions: errors a person caused
// end the run with their text in the log, others are tried again. A
// subject's Load can answer ErrNotFound for a record that is gone.
func (w *Workspace) Automate(k Automation) {
	if w.Rules == nil {
		return
	}
	for i, a := range k.Actions {
		run := a.Run
		k.Actions[i].Run = func(ctx context.Context, c automations.Call) error {
			err := run(ctx, c)
			if err != nil && isRefusal(err) {
				return automations.Refuse(said{err, w.refusalText(ctx, err)})
			}
			return err
		}
	}
	for i, s := range k.Subjects {
		load := s.Load
		k.Subjects[i].Load = func(ctx context.Context, id string) (automations.Values, error) {
			v, err := load(ctx, id)
			switch {
			case errors.Is(err, ErrNotFound):
				return nil, nil
			case err != nil && isRefusal(err):
				return nil, automations.Refuse(said{err, w.refusalText(ctx, err)})
			}
			return v, err
		}
	}
	w.Rules.Register(k.Kit)
	maps.Copy(w.records, k.Records)
	w.ideas = append(w.ideas, k.Ideas...)
}

// said is an error in the reader's words.
type said struct {
	error
	text string
}

func (s said) Error() string { return s.text }
func (s said) Unwrap() error { return s.error }

func isRefusal(err error) bool {
	return errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrInvalid) || errors.Is(err, ErrConflict)
}

func (w *Workspace) refusalText(ctx context.Context, err error) string {
	t := w.Texts.For(ctx)
	if r, ok := errors.AsType[*RefusalError](err); ok {
		return t.T(r.Text, r.Pairs...)
	}
	switch {
	case errors.Is(err, ErrNotFound):
		return t.T("workspace.automation_gone")
	case errors.Is(err, ErrForbidden):
		return t.T("workspace.automation_forbidden")
	}
	return err.Error()
}

// Raise tells the automations that something has happened, in tx, the
// transaction of the change.
func (w *Workspace) Raise(ctx context.Context, tx *sql.Tx, e automations.Event) error {
	if w.Rules == nil {
		return nil
	}
	return w.Rules.Raise(ctx, tx, e)
}

// wireAutomations adds the workspace's own action, and tells people about
// rules that don't work.
func (w *Workspace) wireAutomations() {
	w.records = map[string]func(context.Context, []string) (map[string]Hit, error){}
	if w.Rules == nil || w.Inbox == nil {
		return
	}
	w.Inbox.Kinds(inbox.Kind{ID: kindProblem, Name: "Automations that don't work"}, inbox.Kind{ID: kindMessage, Name: "Messages from automations"})
	w.Inbox.Source("automation-run:", w.resolveProblems)
	w.Inbox.Source("automation-message:", w.resolveMessages)
	w.Rules.OnProblem(func(ctx context.Context, tx *sql.Tx, p automations.Problem) error {
		return w.Inbox.Notify(ctx, tx, inbox.Notification{
			Recipients: []string{p.Rule.Owner}, Kind: kindProblem, Ref: "automation-run:" + p.Run.ID, Group: "automation:" + p.Rule.ID, Perm: PermAdmin, Scope: authz.All,
		})
	})
	w.Automate(Automation{Actions: []automations.ActionType{{
		ID: actionNotify, Label: "workspace.action_notify",
		Params: []automations.Field{
			{ID: "who", Label: "workspace.param_who", Kind: automations.Person, Required: true},
			{ID: "message", Label: "workspace.param_message", Kind: automations.Text, Required: true},
		},
		Run: func(ctx context.Context, c automations.Call) error {
			who := strings.Split(c.Params["who"], ",")
			if who[0] == "" {
				return Refuse(ErrInvalid, "workspace.automation_nobody")
			}
			// The message isn't stored: the run is, and is asked again.
			return w.DB.Tx(ctx, func(tx *sql.Tx) error {
				return w.Inbox.Notify(ctx, tx, inbox.Notification{Recipients: who, Kind: kindMessage, Ref: "automation-message:" + c.Key, Perm: c.Perm, Scope: c.Scope})
			})
		},
	}}})
}

func (w *Workspace) resolveMessages(ctx context.Context, refs []string) (map[string]inbox.Item, error) {
	out := map[string]inbox.Item{}
	for _, ref := range refs {
		c, err := w.Rules.Call(ctx, strings.TrimPrefix(ref, "automation-message:"))
		if errors.Is(err, automations.ErrNotFound) || errors.Is(err, ErrForbidden) {
			continue
		} else if err != nil {
			return nil, err
		}
		hits, err := w.recordsOf(ctx, c.Subject, []string{c.Record})
		if err != nil {
			return nil, err
		}
		if h, ok := hits[c.Record]; ok {
			out[ref] = inbox.Item{Title: c.Params["message"], Text: c.RuleName, Link: h.Path}
		}
	}
	return out, nil
}

func (w *Workspace) resolveProblems(ctx context.Context, refs []string) (map[string]inbox.Item, error) {
	out := map[string]inbox.Item{}
	if err := w.Can(ctx, PermAdmin); errors.Is(err, ErrForbidden) {
		return out, nil
	} else if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		run, err := w.Rules.Run(ctx, strings.TrimPrefix(ref, "automation-run:"))
		if errors.Is(err, automations.ErrNotFound) {
			continue
		} else if err != nil {
			return nil, err
		}
		text := run.Message
		if run.Reason == automations.ReasonLimit {
			text = w.Texts.For(ctx).T("workspace.automation_limit")
		}
		out[ref] = inbox.Item{Title: run.RuleName, Text: text, Link: "settings/automations/" + run.Rule}
	}
	return out, nil
}

func (w *Workspace) recordsOf(ctx context.Context, subject string, ids []string) (map[string]Hit, error) {
	find := w.records[subject]
	if find == nil || len(ids) == 0 {
		return nil, nil
	}
	hits, err := find(ctx, ids)
	if errors.Is(err, ErrForbidden) {
		return nil, nil
	}
	return hits, err
}

// automates reports whether the caller can make automations here.
func (w *Workspace) automates(ctx context.Context) (bool, error) {
	if w.Rules == nil || len(w.Rules.Catalog().Events) == 0 {
		return false, nil
	}
	err := w.Can(ctx, PermAdmin)
	if errors.Is(err, ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

// SaveRule adds or changes an automation, which then runs with the caller's
// rights. They need PermAdmin.
func (w *Workspace) SaveRule(ctx context.Context, r automations.Rule) (automations.Rule, error) {
	if err := w.Can(ctx, PermAdmin); err != nil {
		return automations.Rule{}, err
	}
	saved, err := w.Rules.Save(ctx, r, UserID(ctx))
	if err != nil {
		return automations.Rule{}, w.ruleError(ctx, r, err)
	}
	w.record(ctx, "workspace.automation_saved", saved.ID, map[string]any{"name": saved.Name, "enabled": saved.Enabled})
	return saved, nil
}

// SwitchRule turns an automation on or off. The caller needs PermAdmin.
func (w *Workspace) SwitchRule(ctx context.Context, id string, on bool) error {
	if err := w.Can(ctx, PermAdmin); err != nil {
		return err
	}
	if err := w.Rules.Switch(ctx, id, on, UserID(ctx)); err != nil {
		r, _ := w.Rules.Rule(ctx, id) // only for the text
		return w.ruleError(ctx, r, err)
	}
	w.record(ctx, "workspace.automation_switched", id, map[string]any{"enabled": on})
	return nil
}

// DeleteRule removes an automation. The caller needs PermAdmin.
func (w *Workspace) DeleteRule(ctx context.Context, id string) error {
	if err := w.Can(ctx, PermAdmin); err != nil {
		return err
	}
	if err := w.Rules.Delete(ctx, id); err != nil {
		return w.ruleError(ctx, automations.Rule{}, err)
	}
	w.record(ctx, "workspace.automation_deleted", id, nil)
	return nil
}

// ruleError says what is wrong with r in the caller's words.
func (w *Workspace) ruleError(ctx context.Context, r automations.Rule, err error) error {
	if errors.Is(err, automations.ErrNotFound) {
		return ErrNotFound
	}
	if errors.Is(err, automations.ErrChanged) {
		return Refuse(ErrConflict, "workspace.rule_changed")
	}
	bad, ok := errors.AsType[*automations.InvalidError](err)
	if !ok {
		return err
	}
	parts := strings.Split(bad.Where, ".")
	if len(parts) == 1 {
		switch parts[0] {
		case "rules":
			return Refuse(ErrInvalid, "workspace.rule_rules", "Max", automations.MaxRules)
		case "conditions":
			return Refuse(ErrInvalid, "workspace.rule_conditions", "Max", automations.MaxConditions)
		case "wait":
			return Refuse(ErrInvalid, "workspace.rule_wait", "Max", int(automations.MaxWait/(24*time.Hour)))
		case "actions":
			return Refuse(ErrInvalid, "workspace.rule_actions", "Max", automations.MaxActions)
		}
		return Refuse(ErrInvalid, "workspace.rule_"+parts[0]) // name, event
	}
	n, _ := strconv.Atoi(parts[1])
	if parts[0] == "conditions" {
		return Refuse(ErrInvalid, "workspace.rule_condition", "Number", n+1)
	}
	t := w.Texts.For(ctx)
	for _, a := range w.Rules.Catalog().Actions {
		if n >= len(r.Actions) || a.ID != r.Actions[n].Type || len(parts) < 3 {
			continue
		}
		for _, p := range a.Params {
			if p.ID == parts[2] {
				return Refuse(ErrInvalid, "workspace.rule_param", "Action", t.T(a.Label), "Field", t.T(p.Label))
			}
		}
	}
	return Refuse(ErrInvalid, "workspace.rule_action", "Number", n+1)
}
