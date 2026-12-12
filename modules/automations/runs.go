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

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/tenant"
)

// Status is how far a run has come.
type Status string

// Statuses.
const (
	Waiting Status = "waiting" // for its time, or for another try
	Done    Status = "done"
	Skipped Status = "skipped" // nothing to do any more
	Failed  Status = "failed"
	Stopped Status = "stopped" // it wasn't allowed to run
)

// Why a run ended without being done.
const (
	ReasonGone       = "gone"       // skipped: the record no longer exists
	ReasonConditions = "conditions" // skipped: they no longer matched after the wait
	ReasonAgain      = "again"      // skipped: it happened again, and the wait started over
	ReasonRefused    = "refused"    // failed: an action said no; Message says why
	ReasonError      = "error"      // failed: an action kept failing; the service's log says why
	ReasonUnknown    = "unknown"    // failed: the service no longer has the event or action
	ReasonPaused     = "paused"     // stopped: the rule was paused
	ReasonDeleted    = "deleted"    // stopped: the rule was deleted
	ReasonChanged    = "changed"    // stopped: the rule got another event
	ReasonAccess     = "access"     // stopped: the rule's owner may not see the record
	ReasonLoop       = "loop"       // stopped: the rule had set itself off
	ReasonLimit      = "limit"      // stopped: too many runs in an hour, and the rule is paused
)

// Run is one time a rule's event happened and its conditions matched.
type Run struct {
	ID, Rule string
	// RuleName is what the rule was called then.
	RuleName string
	// Event and Record are what happened to what.
	Event, Record string
	Status        Status
	Reason        string
	// Message is an action's own words, for ReasonRefused.
	Message string
	// Step is how many actions are done, and Did their types.
	Step int
	Did  []string
	// Action is the type of the one that failed.
	Action string
	// At is when it does its work, or did.
	Created, At, Finished time.Time

	scope   string
	chain   []string
	started bool
}

// Event is something that has happened, as a kit raises it.
type Event struct {
	// Type is a registered EventType's id.
	Type string
	// Record is the id of the record it happened to.
	Record string
	// Scope is what the rule's owner needs the event type's permission on,
	// such as authz.All or "project:<id>".
	Scope string
	// Values are the record's values after the change.
	Values Values
	// Fill reads them instead, through the caller's transaction. It is only
	// called when a rule is waiting for the event.
	Fill func(ctx context.Context) (Values, error)
}

type chainKey struct{}

// FromContext returns the rule that is at work in ctx, for an action's own log
// ("moved by the automation …").
func FromContext(ctx context.Context) (id, name string, ok bool) {
	c, ok := ctx.Value(chainKey{}).(working)
	return c.id, c.name, ok
}

type working struct {
	id, name string
	chain    []string // the rules at work, the latest last
}

// Raise starts the rules that e matches, in tx, the caller's transaction:
// what is rolled back starts nothing. Values must come from the caller, so
// nothing is read outside tx.
func (a *Automations) Raise(ctx context.Context, tx *sql.Tx, e Event) error {
	t := a.event(e.Type)
	if t == nil || e.Record == "" || e.Scope == "" {
		return fmt.Errorf("automations: event %q must be registered, and have a record and a scope", e.Type)
	}
	rules, err := a.scanRules(ctx, tx, `AND event = $2 AND enabled = 1 ORDER BY created_ms, id`, e.Type)
	if err != nil {
		return err
	}
	if len(rules) > 0 && e.Fill != nil {
		if e.Values, err = e.Fill(ctx); err != nil {
			return err
		}
	}
	w, _ := ctx.Value(chainKey{}).(working)
	for _, r := range rules {
		if !a.subject(t.Subject).matches(r.Conditions, e.Values) {
			continue
		}
		if err := a.begin(ctx, tx, r, *t, e, w.chain); err != nil {
			return fmt.Errorf("automations: rule %s: %w", r.ID, err)
		}
	}
	return nil
}

// newRunID is random, after the time: runs of the same millisecond are
// listed by id, in the order they were made.
func newRunID() string { return newID("run_" + strconv.FormatInt(time.Now().UnixNano(), 36)) }

func (a *Automations) begin(ctx context.Context, tx *sql.Tx, r Rule, t EventType, e Event, chain []string) error {
	now := a.now()
	run := Run{ID: newRunID(), Rule: r.ID, RuleName: r.Name, Event: e.Type, Record: e.Record, Status: Waiting, Created: now, At: now.Add(r.Wait), scope: e.Scope, chain: chain}
	stop := func(reason string) error {
		run.Status, run.Reason, run.At, run.Finished = Stopped, reason, now, now
		return a.insertRun(ctx, tx, run)
	}
	if slices.Contains(chain, r.ID) || len(chain) >= maxChain {
		return stop(ReasonLoop)
	}
	ok, err := a.az.In(tx).For(tenantOf(ctx), "user:"+r.Owner).Can(ctx, t.Perm, e.Scope)
	if err != nil {
		return err
	}
	if !ok {
		return stop(ReasonAccess)
	}
	var recent int
	if err := tx.QueryRowContext(ctx, a.q(`SELECT COUNT(*) FROM tegel_automation_runs WHERE tenant_id = $1 AND rule_id = $2 AND created_ms > $3`),
		tenantOf(ctx), r.ID, max(now.Add(-time.Hour).UnixMilli(), r.Updated.UnixMilli()-1)).Scan(&recent); err != nil {
		return err
	}
	if recent >= a.cfg.MaxPerHour {
		if _, err := tx.ExecContext(ctx, a.q(`UPDATE tegel_automation_rules SET enabled = 0, paused = 'limit', version = version + 1, updated_ms = $1 WHERE tenant_id = $2 AND id = $3`),
			now.UnixMilli(), tenantOf(ctx), r.ID); err != nil {
			return err
		}
		a.log.WarnContext(ctx, "rule paused: it ran too often", "tenant", tenantOf(ctx), "rule", r.ID, "max_per_hour", a.cfg.MaxPerHour)
		r.Enabled, r.Paused, r.Version = false, PausedLimit, r.Version+1
		if err := stop(ReasonLimit); err != nil {
			return err
		}
		return a.problem(ctx, tx, Problem{Rule: r, Run: run})
	}
	if r.Wait > 0 {
		if _, err := tx.ExecContext(ctx, a.q(`UPDATE tegel_automation_runs SET status = 'skipped', reason = 'again', finished_ms = $1
WHERE tenant_id = $2 AND rule_id = $3 AND record_id = $4 AND status = 'waiting' AND started_ms = 0`), now.UnixMilli(), tenantOf(ctx), r.ID, e.Record); err != nil {
			return err
		}
	}
	if err := a.insertRun(ctx, tx, run); err != nil {
		return err
	}
	_, err = a.queue.Enqueue(ctx, tx, runArgs{Tenant: tenantOf(ctx), ID: run.ID}, jobs.At(run.At))
	return err
}

func (a *Automations) insertRun(ctx context.Context, tx *sql.Tx, r Run) error {
	chain, err := json.Marshal(r.chain)
	if err != nil {
		return err
	}
	var finished int64
	if !r.Finished.IsZero() {
		finished = r.Finished.UnixMilli()
	}
	_, err = tx.ExecContext(ctx, a.q(`INSERT INTO tegel_automation_runs (tenant_id, id, rule_id, rule_name, event, record_id, scope, chain, status, reason, message, step, did, action, created_ms, run_at_ms, started_ms, finished_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, '', 0, '[]', '', $11, $12, 0, $13)`),
		tenantOf(ctx), r.ID, r.Rule, r.RuleName, r.Event, r.Record, r.scope, string(chain), string(r.Status), r.Reason, r.Created.UnixMilli(), r.At.UnixMilli(), finished)
	return err
}

// work is the queue's handler: it does a run whose time has come.
func (a *Automations) work(ctx context.Context, item jobs.Item[runArgs]) error {
	ctx = tenant.With(ctx, item.Args.Tenant)
	runs, err := a.scanRuns(ctx, a.db, `AND id = $2`, item.Args.ID)
	if err != nil {
		return err
	}
	if len(runs) == 0 || runs[0].Status != Waiting {
		return nil // pruned, or ended while it waited
	}
	run := runs[0]
	r, err := a.Rule(ctx, run.Rule)
	if errors.Is(err, ErrNotFound) {
		return a.end(ctx, Rule{}, run, Stopped, ReasonDeleted, "")
	} else if err != nil {
		return err
	}
	t := a.event(run.Event)
	switch {
	case !r.Enabled:
		return a.end(ctx, r, run, Stopped, ReasonPaused, "")
	case r.Event != run.Event:
		return a.end(ctx, r, run, Stopped, ReasonChanged, "")
	case t == nil:
		return a.end(ctx, r, run, Failed, ReasonUnknown, "")
	}
	ok, err := a.az.For(item.Args.Tenant, "user:"+r.Owner).Can(ctx, t.Perm, run.scope)
	if err != nil {
		return err
	}
	if !ok {
		return a.end(ctx, r, run, Stopped, ReasonAccess, "")
	}
	ctx = auth.WithPrincipal(ctx, &auth.Principal{Subject: r.Owner})
	ctx = context.WithValue(ctx, chainKey{}, working{id: r.ID, name: r.Name, chain: append(slices.Clone(run.chain), r.ID)})
	err = a.act(ctx, r, *a.subject(t.Subject), &run)
	switch {
	case err == nil:
		return nil
	case refused(err):
		return a.end(ctx, r, run, Failed, ReasonRefused, err.Error())
	case item.Attempt >= maxAttempts:
		a.log.ErrorContext(ctx, "run failed", "tenant", item.Args.Tenant, "rule", r.ID, "run", run.ID, "step", run.Step, "err", err)
		return a.end(ctx, r, run, Failed, ReasonError, "")
	}
	return err // the queue tries again
}

func (a *Automations) act(ctx context.Context, r Rule, s Subject, run *Run) error {
	values, err := s.Load(ctx, run.Record)
	if err != nil {
		return err
	}
	if values == nil {
		return a.end(ctx, r, *run, Skipped, ReasonGone, "")
	}
	if !run.started {
		if r.Wait > 0 && !s.matches(r.Conditions, values) {
			return a.end(ctx, r, *run, Skipped, ReasonConditions, "")
		}
		// From here the same event again starts a run of its own.
		res, err := a.db.ExecContext(ctx, a.q(`UPDATE tegel_automation_runs SET started_ms = $1 WHERE tenant_id = $2 AND id = $3 AND status = 'waiting'`), a.now().UnixMilli(), tenantOf(ctx), run.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err // ended a moment ago
		}
	}
	for run.Step < len(r.Actions) {
		x := r.Actions[run.Step]
		run.Action = x.Type
		t := a.action(x.Type)
		if t == nil {
			return a.end(ctx, r, *run, Failed, ReasonUnknown, "")
		}
		if err := t.Run(ctx, a.call(r, *run, s, *t, run.Step, values)); err != nil {
			return err
		}
		run.Step, run.Did, run.Action = run.Step+1, append(run.Did, x.Type), ""
		did, err := json.Marshal(run.Did)
		if err != nil {
			return err
		}
		if _, err := a.db.ExecContext(ctx, a.q(`UPDATE tegel_automation_runs SET step = $1, did = $2 WHERE tenant_id = $3 AND id = $4`), run.Step, string(did), tenantOf(ctx), run.ID); err != nil {
			return err
		}
		if run.Step < len(r.Actions) { // the next one sees what this one did
			if values, err = s.Load(ctx, run.Record); err != nil {
				return err
			}
			if values == nil {
				return a.end(ctx, r, *run, Skipped, ReasonGone, "")
			}
		}
	}
	return a.end(ctx, r, *run, Done, "", "")
}

func (a *Automations) call(r Rule, run Run, s Subject, t ActionType, step int, values Values) Call {
	c := Call{
		RuleID: r.ID, RuleName: r.Name, Key: run.ID + ":" + strconv.Itoa(step),
		Subject: s.ID, Record: run.Record, Values: values, Params: s.params(t, r.Actions[step], values), Scope: run.scope,
	}
	if e := a.event(run.Event); e != nil {
		c.Perm = e.Perm
	}
	return c
}

// Call returns what the action with a Call's Key was about, with the record
// and the rule as they are now and as the person in ctx may see them: for
// notifications, which then need no copy of the text. ErrNotFound when the
// rule or the record is gone.
func (a *Automations) Call(ctx context.Context, key string) (Call, error) {
	id, n, _ := strings.Cut(key, ":")
	step, err := strconv.Atoi(n)
	if err != nil {
		return Call{}, ErrNotFound
	}
	run, err := a.Run(ctx, id)
	if err != nil {
		return Call{}, err
	}
	r, err := a.Rule(ctx, run.Rule)
	if err != nil {
		return Call{}, err
	}
	e := a.event(run.Event)
	if e == nil || step < 0 || step >= len(r.Actions) || a.action(r.Actions[step].Type) == nil {
		return Call{}, ErrNotFound
	}
	s := a.subject(e.Subject)
	values, err := s.Load(ctx, run.Record)
	if err != nil {
		return Call{}, err
	}
	if values == nil {
		return Call{}, ErrNotFound
	}
	return a.call(r, run, *s, *a.action(r.Actions[step].Type), step, values), nil
}

// end records how a run ended, and tells about a failed one.
func (a *Automations) end(ctx context.Context, r Rule, run Run, status Status, reason, message string) error {
	if len(message) > 1000 {
		message = strings.ToValidUTF8(message[:1000], "")
	}
	run.Status, run.Reason, run.Message, run.Finished = status, reason, message, a.now()
	if status != Failed {
		run.Action = ""
	}
	return a.db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, a.q(`UPDATE tegel_automation_runs SET status = $1, reason = $2, message = $3, action = $4, finished_ms = $5 WHERE tenant_id = $6 AND id = $7 AND status = 'waiting'`),
			string(status), reason, message, run.Action, run.Finished.UnixMilli(), tenantOf(ctx), run.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 || status != Failed {
			return err
		}
		return a.problem(ctx, tx, Problem{Rule: r, Run: run})
	})
}

func (a *Automations) scanRuns(ctx context.Context, q querier, where string, args ...any) ([]Run, error) {
	rows, err := q.QueryContext(ctx, a.q(`SELECT id, rule_id, rule_name, event, record_id, scope, chain, status, reason, message, step, did, action, created_ms, run_at_ms, started_ms, finished_ms
FROM tegel_automation_runs WHERE tenant_id = $1 `+where), append([]any{tenantOf(ctx)}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("automations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Run
	for rows.Next() {
		var r Run
		var chain, did string
		var created, at, started, finished int64
		if err := rows.Scan(&r.ID, &r.Rule, &r.RuleName, &r.Event, &r.Record, &r.scope, &chain, &r.Status, &r.Reason, &r.Message, &r.Step, &did, &r.Action, &created, &at, &started, &finished); err != nil {
			return nil, fmt.Errorf("automations: %w", err)
		}
		if err := errors.Join(json.Unmarshal([]byte(chain), &r.chain), json.Unmarshal([]byte(did), &r.Did)); err != nil {
			return nil, fmt.Errorf("automations: run %s: %w", r.ID, err)
		}
		r.Created, r.At, r.started = time.UnixMilli(created), time.UnixMilli(at), started != 0
		if finished != 0 {
			r.Finished = time.UnixMilli(finished)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RunFilter chooses runs; empty fields don't limit.
type RunFilter struct {
	Rule   string
	Status Status
	// Before is the last run of the page before.
	Before string
	Limit  int // default 50, at most 200
}

// Runs lists runs, the latest first. What the records are called isn't
// stored, so erasing a person leaves nothing of them here; ask the kit.
func (a *Automations) Runs(ctx context.Context, f RunFilter) ([]Run, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	where, args := "", []any{}
	and := func(sql string, vals ...any) {
		for _, v := range vals {
			args = append(args, v)
			sql = strings.Replace(sql, "?", "$"+strconv.Itoa(len(args)+1), 1)
		}
		where += " AND " + sql
	}
	if f.Rule != "" {
		and("rule_id = ?", f.Rule)
	}
	if f.Status != "" {
		and("status = ?", string(f.Status))
	}
	if f.Before != "" {
		last, err := a.scanRuns(ctx, a.db, `AND id = $2`, f.Before)
		if err != nil {
			return nil, err
		}
		if len(last) == 0 {
			return nil, ErrNotFound
		}
		ms := last[0].Created.UnixMilli()
		and("(created_ms < ? OR (created_ms = ? AND id < ?))", ms, ms, f.Before)
	}
	args = append(args, min(f.Limit, 200))
	return a.scanRuns(ctx, a.db, where+` ORDER BY created_ms DESC, id DESC LIMIT $`+strconv.Itoa(len(args)+1), args...)
}

// Run returns one run.
func (a *Automations) Run(ctx context.Context, id string) (Run, error) {
	runs, err := a.scanRuns(ctx, a.db, `AND id = $2`, id)
	if err != nil {
		return Run{}, err
	}
	if len(runs) == 0 {
		return Run{}, ErrNotFound
	}
	return runs[0], nil
}

// Latest returns the latest run of each rule that has one, by rule id.
func (a *Automations) Latest(ctx context.Context) (map[string]Run, error) {
	runs, err := a.scanRuns(ctx, a.db, `AND id IN (SELECT (SELECT r.id FROM tegel_automation_runs r WHERE r.tenant_id = u.tenant_id AND r.rule_id = u.id ORDER BY r.created_ms DESC, r.id DESC LIMIT 1)
FROM tegel_automation_rules u WHERE u.tenant_id = $2)`, tenantOf(ctx))
	out := map[string]Run{}
	for _, r := range runs {
		out[r.Rule] = r
	}
	return out, err
}

// Prune deletes finished runs older than the retention, in all tenants, and
// returns how many.
func (a *Automations) Prune(ctx context.Context) (int64, error) {
	res, err := a.db.ExecContext(ctx, a.q(`DELETE FROM tegel_automation_runs WHERE created_ms < $1 AND status <> 'waiting'`), a.now().Add(-a.cfg.Retention).UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("automations: %w", err)
	}
	return res.RowsAffected()
}
