package automations_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
)

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// env is a service with one subject, a deal, kept in memory.
type env struct {
	t  testing.TB
	db *db.DB
	az *authz.Authz
	au *automations.Automations

	mu       sync.Mutex
	deals    map[string]automations.Values // by tenant/id
	did      []string
	problems []string
	fail     func(action string, n int) error // nil: nothing fails
	calls    int
	skew     time.Duration
}

func in(company string) context.Context { return tenant.With(context.Background(), company) }

func setup(t testing.TB, vars ...string) *env {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(vars...))
	return setupWith(t, app, sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "a.db"))))
}

func setupWith(t testing.TB, app *core.App, d *db.DB) *env {
	t.Helper()
	e := &env{t: t, db: d, deals: map[string]automations.Values{}}
	migrate.New(app, d, migrate.MustMerge(jobs.Migrations, authz.Migrations, automations.Migrations))
	e.az = authz.New(app, d)
	j := jobs.New(app, jobs.WithTenant(tenant.Lookup, tenant.With))
	e.au = automations.New(app, d, j, e.az, automations.WithQueueOptions(jobs.PollInterval(5*time.Millisecond), jobs.Backoff(time.Millisecond, 2*time.Millisecond)))
	automations.SetClock(e.au, e.now)
	e.au.Register(automations.Kit{
		Subjects: []automations.Subject{{ID: "deal", About: []string{"customer"}, Load: e.load, Fields: []automations.Field{
			{ID: "name", Kind: automations.Text},
			{ID: "value", Kind: automations.Money},
			{ID: "closes", Kind: automations.Date},
			{ID: "owner", Kind: automations.Person},
			{ID: "tags", Kind: automations.Text},
			{ID: "stage", Kind: automations.Choice, Options: func(ctx context.Context) ([]automations.Item, error) {
				return []automations.Item{{ID: "new"}, {ID: "quote"}, {ID: "only-" + tenant.From(ctx)}}, nil
			}},
		}}},
		Events: []automations.EventType{{ID: "deal.moved", Subject: "deal", Perm: "deal.view"}, {ID: "deal.won", Subject: "deal", Perm: "deal.view"}},
		Actions: []automations.ActionType{
			{ID: "note", Subjects: []string{"deal"}, Params: []automations.Field{{ID: "text", Kind: automations.Text, Required: true}, {ID: "to", Kind: automations.Person}}, Run: e.note},
			{ID: "greet", Subjects: []string{"customer"}, Run: func(ctx context.Context, c automations.Call) error {
				return e.act(ctx, "greet", c, c.ID("customer")+" of "+c.ID("deal")+c.ID("other"))
			}},
			{ID: "eat", Subjects: []string{"cake"}, Run: e.move},
			{ID: "move", Params: []automations.Field{{ID: "stage", Kind: automations.Choice, Required: true}}, Run: e.move},
		},
	})
	e.au.OnProblem(func(_ context.Context, _ *sql.Tx, p automations.Problem) error {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.problems = append(e.problems, p.Rule.Name+" "+p.Run.Reason+" "+p.Run.Message)
		return nil
	})
	tegeltest.Start(t, app)
	for _, company := range []string{"acme", "beta"} {
		ctx := in(company)
		must(t, e.az.PutRole(ctx, authz.Role{ID: "seller", Name: "Seller", Permissions: []string{"deal.view"}}))
		for _, user := range []string{"olle", "anna"} {
			must(t, e.az.AddMember(ctx, user))
			must(t, e.az.Grant(ctx, "user:"+user, "seller", authz.All))
		}
	}
	return e
}

func (e *env) now() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return time.Now().Add(e.skew)
}

func (e *env) load(ctx context.Context, id string) (automations.Values, error) {
	if p, ok := auth.From(ctx); !ok || p.Subject == "" {
		return nil, errors.New("nobody is asking")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return maps.Clone(e.deals[tenant.From(ctx)+"/"+id]), nil
}

// act records what an action did, or fails as the test wants.
func (e *env) act(ctx context.Context, action string, c automations.Call, what string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls++
	if e.fail != nil {
		if err := e.fail(action, e.calls); err != nil {
			return err
		}
	}
	p, _ := auth.From(ctx)
	_, rule, _ := automations.FromContext(ctx)
	e.did = append(e.did, fmt.Sprintf("%s/%s %s %s: %s (%s)", tenant.From(ctx), c.Record, p.Subject, action, what, rule))
	return nil
}

func (e *env) note(ctx context.Context, c automations.Call) error {
	what := c.Params["text"]
	if to := c.Params["to"]; to != "" {
		what += " to " + to
	}
	return e.act(ctx, "note", c, what)
}

func (e *env) move(ctx context.Context, c automations.Call) error {
	if err := e.act(ctx, "move", c, c.Params["stage"]); err != nil {
		return err
	}
	return e.change(ctx, c.Record, "deal.moved", automations.Values{"stage": c.Params["stage"]})
}

// change sets values of a deal and raises an event, as a kit does.
func (e *env) change(ctx context.Context, id, event string, set automations.Values) error {
	e.mu.Lock()
	key := tenant.From(ctx) + "/" + id
	v := maps.Clone(e.deals[key])
	if v == nil {
		v = automations.Values{}
	}
	maps.Copy(v, set)
	e.deals[key] = v
	e.mu.Unlock()
	return e.db.Tx(ctx, func(tx *sql.Tx) error {
		return e.au.Raise(ctx, tx, automations.Event{Type: event, Record: id, Scope: authz.All, Values: v})
	})
}

func (e *env) raise(company, id, event string, set automations.Values) {
	e.t.Helper()
	must(e.t, e.change(in(company), id, event, set))
}

func (e *env) save(r automations.Rule) automations.Rule {
	e.t.Helper()
	if r.Actions == nil {
		r.Actions = []automations.Action{{Type: "note", Params: map[string]string{"text": r.Name}}}
	}
	if r.Event == "" {
		r.Event = "deal.moved"
	}
	if r.Owner == "" {
		r.Owner = "olle"
	}
	r, err := e.au.Save(in("acme"), r, r.Owner)
	must(e.t, err)
	return r
}

// log waits until nothing but runs in the future are waiting, and returns
// the runs, the oldest first.
func (e *env) log(company string) []automations.Run {
	e.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(3 * time.Millisecond) {
		runs, err := e.au.Runs(in(company), automations.RunFilter{Limit: 200})
		must(e.t, err)
		if !slices.ContainsFunc(runs, func(r automations.Run) bool {
			return r.Status == automations.Waiting && r.At.Before(e.now().Add(time.Minute))
		}) {
			slices.Reverse(runs)
			return runs
		}
	}
	e.t.Fatal("runs are still waiting")
	return nil
}

func (e *env) expect(company string, want ...string) []automations.Run {
	e.t.Helper()
	runs := e.log(company)
	var got []string
	for _, r := range runs {
		got = append(got, strings.TrimSpace(r.RuleName+" "+string(r.Status)+" "+r.Reason))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		e.t.Fatalf("runs:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	return runs
}

func (e *env) done(want ...string) {
	e.t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if !slices.Equal(e.did, want) {
		e.t.Fatalf("did:\n%s\nwant:\n%s", strings.Join(e.did, "\n"), strings.Join(want, "\n"))
	}
	e.did = nil
}

// everything covers each query once; it runs on both databases.
func (e *env) everything() {
	t := e.t
	r := e.save(automations.Rule{
		Name: " Large  quote ", Enabled: true,
		Conditions: []automations.Condition{{Field: "stage", Op: automations.Is, Value: "quote"}, {Field: "value", Op: automations.Over, Value: "1000"}},
		Actions: []automations.Action{
			{Type: "note", Params: map[string]string{"text": "{name} is at {stage}, {braces}", "to": "{owner}", "junk": "x"}},
			{Type: "note", Params: map[string]string{"text": "second"}},
		},
	})
	if r.Name != "Large quote" || r.Version != 1 || r.Actions[0].Params["junk"] != "" {
		t.Fatalf("%+v", r)
	}
	e.raise("acme", "d1", "deal.moved", automations.Values{"name": "Roof", "stage": "new", "value": 5000, "owner": "anna"})
	e.raise("acme", "d1", "deal.moved", automations.Values{"stage": "quote", "value": 1000})
	e.raise("acme", "d1", "deal.won", automations.Values{"value": 5000})
	e.expect("acme")
	e.raise("acme", "d1", "deal.moved", nil)
	runs := e.expect("acme", "Large quote done")
	e.done("acme/d1 olle note: Roof is at quote, {braces} to anna (Large quote)", "acme/d1 olle note: second (Large quote)")
	if x := runs[0]; x.Rule != r.ID || x.Event != "deal.moved" || x.Record != "d1" || x.Step != 2 || !slices.Equal(x.Did, []string{"note", "note"}) || x.Finished.IsZero() {
		t.Fatalf("%+v", x)
	}

	// Change it, with the version that was read.
	r.Name, r.Wait = "Wait", 7*24*time.Hour
	r.Actions = r.Actions[1:]
	saved, err := e.au.Save(in("acme"), r, "anna")
	must(t, err)
	if _, err := e.au.Save(in("acme"), r, "anna"); !errors.Is(err, automations.ErrChanged) {
		t.Fatal(err)
	}
	got, err := e.au.Rule(in("acme"), r.ID)
	if err != nil || got.Owner != "anna" || got.Version != 2 || got.Wait != r.Wait || len(got.Conditions) != 2 || !got.Enabled || got.Created.UnixMilli() != saved.Created.UnixMilli() {
		t.Fatalf("%+v %v", got, err)
	}

	// The same again starts the wait over; one has waited.
	e.raise("acme", "d1", "deal.moved", nil)
	e.raise("acme", "d1", "deal.moved", nil)
	e.raise("acme", "d2", "deal.moved", automations.Values{"stage": "quote", "value": 9999})
	e.expect("acme", "Large quote done", "Wait skipped again", "Wait waiting", "Wait waiting")
	waiting, err := e.au.Runs(in("acme"), automations.RunFilter{Rule: r.ID, Status: automations.Waiting, Limit: 1})
	if err != nil || len(waiting) != 1 || waiting[0].Record != "d2" {
		t.Fatalf("%+v %v", waiting, err)
	}
	next, err := e.au.Runs(in("acme"), automations.RunFilter{Rule: r.ID, Status: automations.Waiting, Before: waiting[0].ID})
	if err != nil || len(next) != 1 || next[0].Record != "d1" {
		t.Fatalf("%+v %v", next, err)
	}
	if list, err := e.au.Rules(in("acme")); err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	if latest, err := e.au.Latest(in("acme")); err != nil || len(latest) != 1 || latest[r.ID].Record != "d2" {
		t.Fatalf("%+v %v", latest, err)
	}
	must(t, e.au.Delete(in("acme"), r.ID))
	if err := e.au.Delete(in("acme"), r.ID); !errors.Is(err, automations.ErrNotFound) {
		t.Fatal(err)
	}
	e.expect("acme", "Large quote done", "Wait skipped again", "Wait stopped deleted", "Wait stopped deleted")
	e.done()

	e.mu.Lock()
	e.skew = 91 * 24 * time.Hour
	e.mu.Unlock()
	if n, err := e.au.Prune(context.Background()); err != nil || n != 4 {
		t.Fatalf("%d %v", n, err)
	}
}

func TestEverything(t *testing.T) { setup(t).everything() }

func TestNothingStartsWhenRolledBack(t *testing.T) {
	e := setup(t)
	e.save(automations.Rule{Name: "R", Enabled: true})
	stop := errors.New("stop")
	err := e.db.Tx(in("acme"), func(tx *sql.Tx) error {
		must(t, e.au.Raise(in("acme"), tx, automations.Event{Type: "deal.moved", Record: "d", Scope: authz.All, Values: automations.Values{}}))
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	e.expect("acme")
	if err := e.db.Tx(in("acme"), func(tx *sql.Tx) error {
		return e.au.Raise(in("acme"), tx, automations.Event{Type: "deal.lost", Record: "d", Scope: authz.All})
	}); err == nil {
		t.Fatal("raised an event nobody registered")
	}
}

// wait makes a rule's waiting runs due.
func (e *env) pass() {
	e.t.Helper()
	_, err := e.db.ExecContext(context.Background(), `UPDATE tegel_job_items SET run_at_ms = 0 WHERE state = 'pending'`)
	must(e.t, err)
	_, err = e.db.ExecContext(context.Background(), `UPDATE tegel_automation_runs SET run_at_ms = 0 WHERE status = 'waiting'`)
	must(e.t, err)
}

func TestAfterAWait(t *testing.T) {
	e := setup(t)
	atQuote := []automations.Condition{{Field: "stage", Op: automations.Is, Value: "quote"}}
	e.save(automations.Rule{Name: "R", Enabled: true, Wait: time.Hour, Conditions: atQuote, Actions: []automations.Action{{Type: "note", Params: map[string]string{"text": "{name}"}}}})
	for _, id := range []string{"still", "moved", "gone"} {
		e.raise("acme", id, "deal.moved", automations.Values{"stage": "quote", "name": "before"})
	}
	e.expect("acme", "R waiting", "R waiting", "R waiting")
	e.mu.Lock()
	e.deals["acme/still"]["name"] = "now"
	e.deals["acme/moved"]["stage"] = "new"
	delete(e.deals, "acme/gone")
	e.mu.Unlock()
	e.pass()
	e.expect("acme", "R done", "R skipped conditions", "R skipped gone")
	e.done("acme/still olle note: now (R)")
}

// Without a wait the rule was right when it happened, so what changes in
// the second until it runs doesn't matter.
func TestConditionsAreCheckedOnceWithoutAWait(t *testing.T) {
	e := setup(t)
	e.save(automations.Rule{Name: "R", Enabled: true, Conditions: []automations.Condition{{Field: "stage", Op: automations.Is, Value: "quote"}}})
	ctx := in("acme")
	e.mu.Lock()
	e.deals["acme/d"] = automations.Values{"stage": "new"}
	e.mu.Unlock()
	must(t, e.db.Tx(ctx, func(tx *sql.Tx) error {
		return e.au.Raise(ctx, tx, automations.Event{Type: "deal.moved", Record: "d", Scope: authz.All, Values: automations.Values{"stage": "quote"}})
	}))
	e.expect("acme", "R done")
}

func TestWaitingRunsFollowTheRule(t *testing.T) {
	for what, c := range map[string]struct {
		change func(r *automations.Rule)
		want   string
	}{
		"new action": {func(r *automations.Rule) { r.Actions[0].Params["text"] = "new" }, "R done"},
		"paused":     {func(r *automations.Rule) { r.Enabled = false }, "R stopped paused"},
		"event":      {func(r *automations.Rule) { r.Event = "deal.won" }, "R stopped changed"},
	} {
		t.Run(what, func(t *testing.T) {
			e := setup(t)
			r := e.save(automations.Rule{Name: "R", Enabled: true, Wait: time.Hour})
			e.raise("acme", "d", "deal.moved", nil)
			c.change(&r)
			r = e.save(r)
			if r.Enabled == (r.Paused == automations.PausedManual) {
				t.Fatalf("%+v", r)
			}
			e.pass()
			e.expect("acme", c.want)
			if what == "new action" {
				e.done("acme/d olle note: new (R)")
			} else {
				e.done()
			}
		})
	}
}

func TestAFailedActionIsTriedAgain(t *testing.T) {
	e := setup(t)
	two := []automations.Action{{Type: "note", Params: map[string]string{"text": "one"}}, {Type: "note", Params: map[string]string{"text": "two"}}}
	e.save(automations.Rule{Name: "R", Enabled: true, Actions: two})
	e.fail = func(_ string, n int) error {
		if n == 2 || n == 3 {
			return errors.New("the network")
		}
		return nil
	}
	e.raise("acme", "d", "deal.moved", automations.Values{})
	e.expect("acme", "R done")
	e.done("acme/d olle note: one (R)", "acme/d olle note: two (R)") // the first wasn't repeated
}

func TestGivingUp(t *testing.T) {
	for what, c := range map[string]struct {
		err           error
		reason, words string
		calls         int
	}{
		"refused": {automations.Refuse(errors.New("The deal is closed.")), "refused", "The deal is closed.", 1},
		"error":   {errors.New("secret: dsn=postgres://"), "error", "", 8},
	} {
		t.Run(what, func(t *testing.T) {
			e := setup(t)
			e.save(automations.Rule{Name: "R", Enabled: true})
			e.fail = func(string, int) error { return fmt.Errorf("note: %w", c.err) }
			e.raise("acme", "d", "deal.moved", automations.Values{})
			run := e.expect("acme", "R failed "+c.reason)[0]
			if !strings.HasSuffix(run.Message, c.words) || (c.words == "" && run.Message != "") || e.calls != c.calls {
				t.Fatalf("%+v after %d calls", run, e.calls)
			}
			if run.Action != "note" || len(run.Did) != 0 {
				t.Fatalf("%+v", run)
			}
			if len(e.problems) != 1 || !strings.HasPrefix(e.problems[0], "R "+c.reason) {
				t.Fatalf("%q", e.problems)
			}
		})
	}
}

// A rule that moves deals when deals are moved doesn't go on for ever, and
// neither do two that set each other off.
func TestLoops(t *testing.T) {
	e := setup(t)
	move := func(to string) []automations.Action {
		return []automations.Action{{Type: "move", Params: map[string]string{"stage": to}}}
	}
	at := func(s string) []automations.Condition {
		return []automations.Condition{{Field: "stage", Op: automations.Is, Value: s}}
	}
	e.save(automations.Rule{Name: "There", Enabled: true, Conditions: at("new"), Actions: move("quote")})
	e.save(automations.Rule{Name: "Back", Enabled: true, Conditions: at("quote"), Actions: move("new")})
	e.raise("acme", "d", "deal.moved", automations.Values{"stage": "new"})
	e.eventually(func() bool { return len(e.log("acme")) == 3 })
	e.expect("acme", "There done", "Back done", "There stopped loop")

	// The chain isn't forgotten while a rule waits.
	e = setup(t)
	e.save(automations.Rule{Name: "R", Enabled: true, Wait: time.Hour, Actions: move("quote")})
	e.raise("acme", "d", "deal.moved", automations.Values{"stage": "new"})
	e.pass()
	e.eventually(func() bool { return len(e.log("acme")) == 2 })
	e.expect("acme", "R done", "R stopped loop")
}

func TestAChainHasAnEnd(t *testing.T) {
	e := setup(t)
	for n := range 7 {
		e.save(automations.Rule{
			Name: fmt.Sprint("R", n), Enabled: true,
			Conditions: []automations.Condition{{Field: "name", Op: automations.Is, Value: strings.Repeat("x", n+1)}},
			Actions:    []automations.Action{{Type: "note", Params: map[string]string{"text": "x"}}, {Type: "move", Params: map[string]string{"stage": "quote"}}},
		})
	}
	e.fail = func(action string, _ int) error { // each step makes the next rule match
		if action == "note" {
			v := maps.Clone(e.deals["acme/d"])
			v["name"] = v["name"].(string) + "x"
			e.deals["acme/d"] = v
		}
		return nil
	}
	e.raise("acme", "d", "deal.moved", automations.Values{"name": "x"})
	e.eventually(func() bool { return len(e.log("acme")) == 6 })
	e.expect("acme", "R0 done", "R1 done", "R2 done", "R3 done", "R4 done", "R5 stopped loop")
}

func (e *env) eventually(ok func() bool) {
	e.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(3 * time.Millisecond) {
		if time.Now().After(deadline) {
			e.t.Fatal("waited in vain")
		}
	}
}

func TestRightsAreTheOwners(t *testing.T) {
	e := setup(t)
	e.save(automations.Rule{Name: "Now", Enabled: true, Owner: "anna"})
	e.save(automations.Rule{Name: "Later", Enabled: true, Owner: "anna", Wait: time.Hour})
	e.raise("acme", "d", "deal.moved", automations.Values{})
	e.expect("acme", "Now done", "Later waiting")
	e.done("acme/d anna note: Now (Now)")
	must(t, e.az.RemoveMember(in("acme"), "anna"))
	e.pass()
	e.expect("acme", "Now done", "Later stopped access")
	e.raise("acme", "d", "deal.moved", nil)
	e.expect("acme", "Now done", "Later stopped access", "Now stopped access", "Later stopped access")
	e.done()
}

func TestARuleThatRunsTooOftenIsPaused(t *testing.T) {
	e := setup(t, "TEGEL_AUTOMATIONS_MAX_PER_HOUR=3")
	r := e.save(automations.Rule{Name: "R", Enabled: true})
	for n := range 6 {
		e.raise("acme", fmt.Sprint(n), "deal.moved", automations.Values{})
	}
	runs := e.log("acme")
	if len(runs) != 4 || !slices.ContainsFunc(runs, func(x automations.Run) bool { return x.Reason == automations.ReasonLimit }) {
		t.Fatalf("%+v", runs)
	}
	got, err := e.au.Rule(in("acme"), r.ID)
	must(t, err)
	if got.Enabled || got.Paused != automations.PausedLimit || len(e.problems) != 1 {
		t.Fatalf("%+v %q", got, e.problems)
	}
	// Turned on again it starts over.
	got.Enabled = true
	time.Sleep(3 * time.Millisecond)
	e.save(got)
	e.raise("acme", "7", "deal.moved", automations.Values{})
	if runs := e.log("acme"); len(runs) != 5 {
		t.Fatalf("%d runs", len(runs))
	}
}

func TestCompaniesAreApart(t *testing.T) {
	e := setup(t)
	r := e.save(automations.Rule{Name: "R", Enabled: true, Wait: time.Hour})
	e.raise("beta", "d", "deal.moved", automations.Values{})
	e.raise("acme", "d", "deal.moved", automations.Values{})
	e.expect("beta")
	run := e.expect("acme", "R waiting")[0]
	if _, err := e.au.Rule(in("beta"), r.ID); !errors.Is(err, automations.ErrNotFound) {
		t.Error(err)
	}
	if _, err := e.au.Save(in("beta"), r, "olle"); !errors.Is(err, automations.ErrNotFound) {
		t.Error(err)
	}
	if err := e.au.Delete(in("beta"), r.ID); !errors.Is(err, automations.ErrNotFound) {
		t.Error(err)
	}
	if _, err := e.au.Runs(in("beta"), automations.RunFilter{Before: run.ID}); !errors.Is(err, automations.ErrNotFound) {
		t.Error(err)
	}
	if list, err := e.au.Rules(in("beta")); err != nil || len(list) != 0 {
		t.Errorf("%v %v", list, err)
	}

	// A copy with the same ids in the other company isn't touched.
	for _, table := range []string{"rules", "runs"} {
		cols := map[string]string{"rules": "id, name, event, conditions, wait_ms, actions, owner_id, enabled, paused, version, created_ms, updated_ms", "runs": "id, rule_id, rule_name, event, record_id, scope, chain, status, reason, message, step, did, action, created_ms, run_at_ms, started_ms, finished_ms"}[table]
		_, err := e.db.ExecContext(in("beta"), "INSERT INTO tegel_automation_"+table+" (tenant_id, "+cols+") SELECT 'beta', "+cols+" FROM tegel_automation_"+table+" WHERE tenant_id = 'acme'") //nolint:gosec // our own tables
		must(t, err)
	}
	e.pass()
	e.expect("acme", "R done")
	e.raise("acme", "d", "deal.moved", nil)
	e.raise("acme", "d", "deal.moved", nil) // starts the wait over
	e.expect("acme", "R done", "R skipped again", "R waiting")
	e.save(func() automations.Rule { r.Name = "Other"; return r }())
	r.Version++
	r.Enabled = false
	e.save(r)
	must(t, e.au.Delete(in("acme"), r.ID))
	if _, err := e.au.Run(in("gone"), run.ID); !errors.Is(err, automations.ErrNotFound) {
		t.Error(err)
	}
	theirs, err := e.au.Runs(in("beta"), automations.RunFilter{})
	if err != nil || len(theirs) != 1 || theirs[0].Status != automations.Waiting || theirs[0].Step != 0 {
		t.Fatalf("%+v %v", theirs, err)
	}
	if x, err := e.au.Rule(in("beta"), r.ID); err != nil || x.Name != "R" || x.Version != 1 || !x.Enabled {
		t.Fatalf("%+v %v", x, err)
	}
}

func TestWhatARuleMayNotBe(t *testing.T) {
	e := setup(t)
	for want, change := range map[string]func(r *automations.Rule){
		"name missing":        func(r *automations.Rule) { r.Name = "  " },
		"event unknown":       func(r *automations.Rule) { r.Event = "deal.eaten" },
		"wait value":          func(r *automations.Rule) { r.Wait = 367 * 24 * time.Hour },
		"conditions too_many": func(r *automations.Rule) { r.Conditions = make([]automations.Condition, 21) },
		"conditions.0 unknown": func(r *automations.Rule) {
			r.Conditions = []automations.Condition{{Field: "colour", Op: automations.Is, Value: "x"}}
		},
		"conditions.1 unknown": func(r *automations.Rule) {
			r.Conditions = []automations.Condition{{Field: "name", Op: automations.Empty}, {Field: "name", Op: automations.Over, Value: "1"}}
		},
		"conditions.0 missing": func(r *automations.Rule) { r.Conditions = []automations.Condition{{Field: "name", Op: automations.Is}} },
		"conditions.0 value": func(r *automations.Rule) {
			r.Conditions = []automations.Condition{{Field: "stage", Op: automations.Is, Value: "only-beta"}}
		},
		"actions missing":        func(r *automations.Rule) { r.Actions = []automations.Action{} },
		"actions too_many":       func(r *automations.Rule) { r.Actions = make([]automations.Action, 11) },
		"actions.0 unknown":      func(r *automations.Rule) { r.Actions[0].Type = "eat" },
		"actions.0.text missing": func(r *automations.Rule) { r.Actions[0].Params = nil },
		"actions.0.to value":     func(r *automations.Rule) { r.Actions[0].Params["to"] = "{stage}" },
	} {
		r := automations.Rule{Name: "R", Event: "deal.moved", Enabled: true, Actions: []automations.Action{{Type: "note", Params: map[string]string{"text": "x"}}}}
		change(&r)
		_, err := e.au.Save(in("acme"), r, "olle")
		bad, ok := errors.AsType[*automations.InvalidError](err)
		if !ok || bad.Where+" "+bad.Code != want {
			t.Errorf("want %s: %v", want, err)
		}
	}
	for n := range automations.MaxRules {
		e.save(automations.Rule{Name: fmt.Sprint(n)})
	}
	_, err := e.au.Save(in("acme"), automations.Rule{Name: "R", Event: "deal.moved", Actions: []automations.Action{{Type: "note", Params: map[string]string{"text": "x"}}}}, "olle")
	if bad, ok := errors.AsType[*automations.InvalidError](err); !ok || bad.Where != "rules" {
		t.Error(err)
	}
	if _, err := e.au.Save(in("beta"), automations.Rule{Name: "R", Event: "deal.moved", Actions: []automations.Action{{Type: "note", Params: map[string]string{"text": "x"}}}}, "olle"); err != nil {
		t.Errorf("another company's rules count: %v", err)
	}
}

// A wait can be longer than the log is kept.
func TestPruningKeepsWhatWaits(t *testing.T) {
	e := setup(t, "TEGEL_AUTOMATIONS_RETENTION=1h")
	e.save(automations.Rule{Name: "Later", Enabled: true, Wait: 300 * 24 * time.Hour})
	e.save(automations.Rule{Name: "Now", Enabled: true})
	e.raise("acme", "d", "deal.moved", automations.Values{})
	e.expect("acme", "Later waiting", "Now done")
	e.mu.Lock()
	e.skew = 2 * time.Hour
	e.mu.Unlock()
	if n, err := e.au.Prune(context.Background()); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	e.expect("acme", "Later waiting")
}

// What a rule has begun it finishes, even if the same happens again before
// the next try.
func TestTheSameAgainDoesNotEndWhatHasBegun(t *testing.T) {
	e := setup(t)
	e.save(automations.Rule{Name: "R", Enabled: true, Wait: time.Hour, Actions: []automations.Action{
		{Type: "note", Params: map[string]string{"text": "one"}}, {Type: "note", Params: map[string]string{"text": "two"}},
	}})
	failing := true
	e.fail = func(_ string, n int) error {
		if failing && n > 1 {
			return errors.New("the network")
		}
		return nil
	}
	e.raise("acme", "d", "deal.moved", automations.Values{})
	e.pass()
	e.eventually(func() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.calls > 1 })
	e.raise("acme", "d", "deal.moved", nil)
	e.mu.Lock()
	failing = false
	e.mu.Unlock()
	e.expect("acme", "R done", "R waiting")
	e.done("acme/d olle note: one (R)", "acme/d olle note: two (R)")
}

func TestConditions(t *testing.T) {
	e := setup(t)
	v := automations.Values{"name": "New Roof", "value": int64(900), "closes": "2026-12-31", "stage": "quote", "tags": []string{"vip", "hotel"}, "owner": ""}
	cond := func(f string, op automations.Op, value string) automations.Condition {
		return automations.Condition{Field: f, Op: op, Value: value}
	}
	for i, c := range []struct {
		c    automations.Condition
		want bool
	}{
		{cond("name", automations.Is, "new roof"), true},
		{cond("name", automations.Contains, "ROOF"), true},
		{cond("name", automations.Contains, "floor"), false},
		{cond("value", automations.Over, "1000"), false}, // as numbers, not texts
		{cond("value", automations.Under, "1000"), true},
		{cond("value", automations.Over, "900"), false},
		{cond("value", automations.Is, "900.0"), true},
		{cond("closes", automations.Under, "2027-01-01"), true},
		{cond("closes", automations.Over, "2027-01-01"), false},
		{cond("stage", automations.IsNot, "new"), true},
		{cond("stage", automations.IsNot, "quote"), false},
		{cond("tags", automations.Is, "hotel"), true},
		{cond("tags", automations.IsNot, "vip"), false},
		{cond("owner", automations.Empty, ""), true},
		{cond("owner", automations.NotEmpty, ""), false},
		{cond("owner", automations.IsNot, "anna"), true},
	} {
		name := fmt.Sprintf("%s %s %s", c.c.Field, c.c.Op, c.c.Value)
		r := e.save(automations.Rule{Name: fmt.Sprint(i), Enabled: true, Conditions: []automations.Condition{c.c}})
		e.raise("acme", "d", "deal.moved", v)
		runs, err := e.au.Runs(in("acme"), automations.RunFilter{Rule: r.ID})
		must(t, err)
		if (len(runs) == 1) != c.want {
			t.Errorf("%s: %d runs", name, len(runs))
		}
		must(t, e.au.Delete(in("acme"), r.ID))
	}
}

func TestRegistering(t *testing.T) {
	app := tegeltest.New(t)
	d := sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "a.db")))
	au := automations.New(app, d, jobs.New(app), authz.New(app, d))
	load := func(context.Context, string) (automations.Values, error) { return nil, nil }
	au.Register(automations.Kit{
		Subjects: []automations.Subject{{ID: "deal", Load: load}, {ID: "deal", Load: load}},
		Events:   []automations.EventType{{ID: "x", Subject: "nope", Perm: "p"}, {ID: "y", Subject: "deal"}},
		Actions:  []automations.ActionType{{ID: "z"}},
	})
	err := app.RunContext(context.Background())
	if err == nil {
		t.Fatal("started")
	}
	for _, want := range []string{`subject "deal"`, `event "x"`, `event "y"`, `action "z"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("no %s in %v", want, err)
		}
	}
}

// BenchmarkRaise has 100 rules for the event, none of which match, and is
// what they add to each change.
func BenchmarkRaise(b *testing.B) {
	e := setup(b)
	for n := range automations.MaxRules {
		e.save(automations.Rule{Name: fmt.Sprint(n), Enabled: true, Conditions: []automations.Condition{{Field: "name", Op: automations.Is, Value: "x"}}})
	}
	for b.Loop() {
		e.raise("acme", "d", "deal.moved", automations.Values{})
	}
}

// Amounts and people are written out in texts, and stay values elsewhere.
func TestShownValues(t *testing.T) {
	e := setup(t)
	r := e.save(automations.Rule{Name: "R", Enabled: true, Wait: time.Hour, Conditions: []automations.Condition{{Field: "value", Op: automations.Over, Value: "1000"}}, Actions: []automations.Action{
		{Type: "note", Params: map[string]string{"text": "{value} by {owner}", "to": "{owner}"}},
	}})
	e.raise("acme", "d", "deal.moved", automations.Values{"value": automations.Shown{Value: 500000, Text: "5 000 kr"}, "owner": automations.Shown{Value: "anna", Text: "Anna Ek"}})
	e.pass()
	run := e.expect("acme", "R done")[0]
	e.done("acme/d olle note: 5 000 kr by Anna Ek to anna (R)")

	// A notification asks for the same again, as the record is now.
	ctx := auth.WithPrincipal(in("acme"), &auth.Principal{Subject: "anna"})
	c, err := e.au.Call(ctx, run.ID+":0")
	if err != nil || c.Params["text"] != "5 000 kr by Anna Ek" || c.Record != "d" || c.Perm != "deal.view" || c.Scope != authz.All {
		t.Fatalf("%+v %v", c, err)
	}
	for _, key := range []string{run.ID + ":1", run.ID + ":-1", run.ID, "x:0", ""} {
		if _, err := e.au.Call(ctx, key); !errors.Is(err, automations.ErrNotFound) {
			t.Errorf("%q: %v", key, err)
		}
	}
	e.mu.Lock()
	delete(e.deals, "acme/d")
	e.mu.Unlock()
	if _, err := e.au.Call(ctx, run.ID+":0"); !errors.Is(err, automations.ErrNotFound) {
		t.Error(err)
	}
	must(t, e.au.Delete(in("acme"), r.ID))
	if _, err := e.au.Call(ctx, run.ID+":0"); !errors.Is(err, automations.ErrNotFound) {
		t.Error(err)
	}
}

// Off works even for a rule that could no longer be saved.
func TestSwitch(t *testing.T) {
	e := setup(t)
	r := e.save(automations.Rule{Name: "R", Enabled: true, Wait: time.Hour})
	e.raise("acme", "d", "deal.moved", automations.Values{})
	_, err := e.db.ExecContext(context.Background(), `UPDATE tegel_automation_rules SET conditions = '[{"field":"stage","op":"is","value":"removed"}]'`)
	must(t, err)
	must(t, e.au.Switch(in("acme"), r.ID, false, "anna"))
	e.expect("acme", "R stopped paused")
	got, err := e.au.Rule(in("acme"), r.ID)
	if err != nil || got.Enabled || got.Paused != automations.PausedManual || got.Owner != "olle" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, ok := errors.AsType[*automations.InvalidError](e.au.Switch(in("acme"), r.ID, true, "anna")); !ok {
		t.Fatal("turned on a rule that isn't valid")
	}
	got.Conditions = nil
	e.save(got)
	must(t, e.au.Switch(in("acme"), r.ID, false, "olle"))
	must(t, e.au.Switch(in("acme"), r.ID, true, "anna"))
	if got, err := e.au.Rule(in("acme"), r.ID); err != nil || !got.Enabled || got.Owner != "anna" || got.Paused != "" {
		t.Fatalf("%+v %v", got, err)
	}
	for _, on := range []bool{true, false} {
		if err := e.au.Switch(in("beta"), r.ID, on, "olle"); !errors.Is(err, automations.ErrNotFound) {
			t.Error(err)
		}
	}
}

// A deal is about a customer, so what can be done to customers can be done
// to the deal's.
func TestActionsOnWhatARecordIsAbout(t *testing.T) {
	e := setup(t)
	e.save(automations.Rule{Name: "R", Enabled: true, Actions: []automations.Action{{Type: "greet"}}})
	e.raise("acme", "d", "deal.moved", automations.Values{"customer_id": "c"})
	e.expect("acme", "R done")
	e.done("acme/d olle greet: c of d (R)")
	_, err := e.au.Save(in("acme"), automations.Rule{Name: "R", Event: "deal.moved", Actions: []automations.Action{{Type: "eat"}}}, "olle")
	if bad, ok := errors.AsType[*automations.InvalidError](err); !ok || bad.Where != "actions.0" {
		t.Fatal(err)
	}
}

// Values are read only for events that a rule waits for.
func TestFill(t *testing.T) {
	e := setup(t)
	r := e.save(automations.Rule{Name: "R", Conditions: []automations.Condition{{Field: "name", Op: automations.Is, Value: "x"}}})
	asked := 0
	raise := func(fail error) error {
		return e.db.Tx(in("acme"), func(tx *sql.Tx) error {
			return e.au.Raise(in("acme"), tx, automations.Event{Type: "deal.moved", Record: "d", Scope: authz.All, Fill: func(context.Context) (automations.Values, error) {
				asked++
				return automations.Values{"name": "x"}, fail
			}})
		})
	}
	must(t, raise(nil))
	if asked != 0 {
		t.Fatal("asked for nothing")
	}
	must(t, e.au.Switch(in("acme"), r.ID, true, "olle"))
	must(t, raise(nil))
	if stop := errors.New("stop"); !errors.Is(raise(stop), stop) || asked != 2 {
		t.Fatal(asked)
	}
	if runs := e.log("acme"); len(runs) != 1 {
		t.Fatalf("%+v", runs)
	}
}
