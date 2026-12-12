package tracker_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/kits/tracker/internal/workspace"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
)

// ruled is a world with automations.
type ruled struct {
	*world
	au   *automations.Automations
	seen map[string]bool
}

func startRuled(t testing.TB, app *core.App, d *db.DB) *ruled {
	t.Helper()
	r := &ruled{seen: map[string]bool{}}
	r.world = newWorldOn(t, startWith(t, app, d, func(app *core.App, ws *workspace.Deps, _ *tracker.Deps) {
		j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(ws.DB)), jobs.WithTenant(tenant.Lookup, tenant.With))
		r.au = automations.New(app, ws.DB, j, ws.Authz, automations.WithQueueOptions(jobs.PollInterval(5*time.Millisecond)))
		ws.Rules = r.au
	}))
	return r
}

func newRuled(t testing.TB) *ruled {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+t.TempDir()+"/tracker.db", "TEGEL_STORAGE_ROOT="+t.TempDir()))
	return startRuled(t, app, sqlite.New(app))
}

type params = map[string]string

func do(action string, p params) automations.Action {
	return automations.Action{Type: action, Params: p}
}

func when(field string, op automations.Op, value string) []automations.Condition {
	return []automations.Condition{{Field: field, Op: op, Value: value}}
}

// rule saves an automation as the owner, named after its event.
func (r *ruled) rule(event string, conditions []automations.Condition, actions ...automations.Action) {
	r.t.Helper()
	_, err := r.ws.SaveRule(r.as("olle"), automations.Rule{Name: event, Event: event, Enabled: true, Conditions: conditions, Actions: actions})
	r.must(err)
}

// expect waits until the automations are at rest, and compares what their
// runs came to since the last time, sorted.
func (r *ruled) expect(want string) {
	r.t.Helper()
	var all []automations.Run
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		waiting, err := r.au.Runs(r.in("acme"), automations.RunFilter{Status: automations.Waiting})
		r.must(err)
		all, err = r.au.Runs(r.in("acme"), automations.RunFilter{})
		r.must(err)
		if len(waiting) == 0 {
			break
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("still waiting: %+v", waiting)
		}
	}
	var out []string
	for _, x := range all {
		if !r.seen[x.ID] {
			r.seen[x.ID] = true
			out = append(out, strings.Join(strings.Fields(x.RuleName+" "+string(x.Status)+" "+x.Reason+" "+x.Message), " "))
		}
	}
	slices.Sort(out)
	if got := strings.Join(out, " | "); got != want {
		r.t.Fatalf("automations:\n%s\nwant\n%s", got, want)
	}
}

func (r *ruled) comments(ref string) string {
	r.t.Helper()
	list, err := r.tr.Comments(r.as("olle"), ref)
	r.must(err)
	var out []string
	for _, c := range list {
		out = append(out, c.Author+"/"+c.Automation+": "+c.Body)
	}
	return strings.Join(out, " | ")
}

func (r *ruled) told(ctx context.Context) int {
	r.t.Helper()
	page, err := r.ib.List(ctx, inbox.ListOptions{})
	r.must(err)
	n := 0
	for _, e := range page.Entries {
		n += e.Count
	}
	return n
}

// automate goes through every event and action; also run on Postgres.
func (r *ruled) automate() {
	t := r.t
	r.rule("task.created", when("type", automations.Is, "bug"), do("tracker.assign", params{"who": "anna"}))
	r.rule("task.assigned", when("title", automations.Contains, "log"), do("tracker.comment", params{"text": "{assignee} takes {key} in {project}, {status}"}))
	r.rule("task.status_changed", when("category", automations.Is, "done"), do("tracker.create", params{"project": r.fe.ID, "type": "task", "title": "Tell about {title}", "who": "{reporter}", "days": "7", "text": "From {key}"}))
	r.rule("task.commented", when("status", automations.Is, "blocked"), do("tracker.status", params{"status": "in-progress"}))
	r.rule("task.due", nil, do("workspace.notify", params{"who": "{assignee}", "message": "{key} is due {due}"}))

	// A bug is given to Anna, and that is written down as the automation's.
	bug := r.create("bert", tracker.NewTask{ProjectID: r.be.ID, TypeID: "bug", Title: "Login fails"})
	r.expect("task.assigned done | task.created done")
	if got := r.get("bert", bug.Key); got.AssigneeID != "anna" {
		t.Fatalf("%+v", got)
	}
	if got := r.comments(bug.Key); got != "olle/task.assigned: Anna takes BE-1 in Backend, To do" {
		t.Fatal(got)
	}
	h, err := r.tr.History(r.as("bert"), bug.Key)
	r.must(err)
	if h[0].Automation != "" || h[1].Field != "assignee" || h[1].Actor != "olle" || h[1].Automation != "task.created" {
		t.Fatalf("%+v", h)
	}
	if n := r.told(r.as("anna")); n == 0 {
		t.Fatal("Anna wasn't told")
	}

	// Commenting on blocked work starts it again; only then.
	_, err = r.tr.AddComment(r.as("anna"), bug.Key, tracker.NewComment{Body: "hm"})
	r.must(err)
	r.expect("")
	_, err = r.tr.Update(r.as("anna"), bug.Key, tracker.Patch{StatusID: new("blocked")})
	r.must(err)
	_, err = r.tr.AddComment(r.as("anna"), bug.Key, tracker.NewComment{Body: "found it"})
	r.must(err)
	r.expect("task.commented done")
	if got := r.get("anna", bug.Key); got.StatusID != "in-progress" {
		t.Fatalf("%+v", got)
	}

	// Done work gives somebody else something to do.
	_, err = r.tr.Update(r.as("anna"), bug.Key, tracker.Patch{StatusID: new("done")})
	r.must(err)
	r.expect("task.assigned done | task.status_changed done")
	next := r.get("bert", "FE-1")
	due := time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)
	if next.Title != "Tell about Login fails" || next.AssigneeID != "bert" || next.Due != due || next.Description != "From BE-1" || next.ReporterID != "olle" {
		t.Fatalf("%+v", next)
	}
	// A task an automation adds isn't followed by the automation's owner.
	if w, err := r.tr.Watchers(r.as("olle"), next.Key); err != nil || slices.Contains(w, "olle") {
		t.Fatalf("%v %v", w, err)
	}

	// Due tasks are told of once for each date, unless they are done.
	today := time.Now().UTC().Format(time.DateOnly)
	for _, ref := range []string{bug.Key, next.Key} {
		_, err = r.tr.Update(r.as("olle"), ref, tracker.Patch{Due: new(today)})
		r.must(err)
	}
	r.must(r.tr.TellDue(context.Background()))
	r.expect("task.due done")
	r.must(r.tr.TellDue(context.Background()))
	r.expect("")
	if got := r.get("bert", next.Key); got.Version != 2 {
		t.Fatalf("telling changed the task: %+v", got)
	}
	_, err = r.tr.Update(r.as("olle"), next.Key, tracker.Patch{Due: new("2026-01-01")})
	r.must(err)
	r.must(r.tr.TellDue(context.Background()))
	r.expect("task.due done")
}

func TestAutomations(t *testing.T) { newRuled(t).automate() }

// An automation's owner is told of what it gives them: it wasn't them who
// did it.
func TestAutomationsTellTheirOwner(t *testing.T) {
	r := newRuled(t)
	r.rule("task.created", nil, do("tracker.assign", params{"who": "olle"}))
	r.create("bert", tracker.NewTask{ProjectID: r.be.ID, TypeID: "task", Title: "API"})
	r.expect("task.created done")
	if n := r.told(r.as("olle")); n != 1 {
		t.Fatalf("told %d times", n)
	}
}

// What can't be done is said in words, and other projects' tasks stay
// out of reach for a rule whose owner can't see them.
func TestAutomationsRefuse(t *testing.T) {
	r := newRuled(t)
	r.rule("task.created", when("project", automations.Is, r.be.ID), do("tracker.assign", params{"who": "nobody"}))
	r.create("bert", tracker.NewTask{ProjectID: r.fe.ID, TypeID: "task", Title: "Elsewhere"})
	r.expect("")
	if _, err := r.ws.SaveRule(r.as("olle"), automations.Rule{Name: "x", Event: "task.created", Enabled: true, Actions: []automations.Action{do("tracker.status", params{"status": "gone"})}}); err == nil {
		t.Fatal("saved a status that isn't there")
	}
}

// The ideas can be saved as they are, once what is empty has been chosen.
func TestAutomationIdeas(t *testing.T) {
	r := newRuled(t)
	for _, lang := range []string{"en", "sv"} {
		for _, i := range tracker.Ideas(r.tr) {
			rule, err := i.Rule(r.as("olle"), r.ws.Texts.In(lang))
			r.must(err)
			rule.Name = i.Name
			if _, err := r.ws.SaveRule(r.as("olle"), rule); err != nil {
				t.Errorf("%s %s: %v", lang, i.Name, err)
			}
		}
	}
}
