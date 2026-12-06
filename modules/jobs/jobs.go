// Package jobs runs scheduled jobs and on-demand background tasks. With a
// shared Store (NewSQLStore), each schedule slot runs on exactly one
// replica and a task never runs twice at once.
package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/robfig/cron/v3"

	"github.com/iszla/tegel/core"
)

// ErrRunning means the task is already running, here or on another replica.
var ErrRunning = errors.New("jobs: already running")

// Config is the jobs config section.
type Config struct {
	// Scheduler runs schedules on this instance. Tasks run either way.
	Scheduler bool `config:"scheduler"`
	// Schedules overrides schedules by job name: "off", "@every 5m", or a
	// cron expression.
	Schedules map[string]string `config:"schedules"`
	// LeaseTTL is how long a run holds its lock without renewal.
	LeaseTTL time.Duration `config:"lease_ttl"`
	// Workers processes queue items on this instance (under serve).
	Workers bool `config:"workers"`
}

// DefaultConfig returns the defaults.
func DefaultConfig() Config {
	return Config{Scheduler: true, Schedules: map[string]string{}, LeaseTTL: time.Minute, Workers: true}
}

// Validate checks the config.
func (c Config) Validate() error {
	if c.LeaseTTL < time.Second {
		return errors.New("lease_ttl must be at least 1s")
	}
	return nil
}

// Option configures Jobs.
type Option func(*Jobs)

// WithStore shares leases between replicas (default: NewMemoryStore()).
func WithStore(s Store) Option { return func(j *Jobs) { j.store = s } }

// WithTenant lets queues carry tenants without jobs importing a tenant
// module: lookup reads the tenant of an enqueuing ctx, with puts it into a
// handler's ctx. With tegel's tenant module: WithTenant(tenant.Lookup,
// tenant.With).
func WithTenant(lookup func(context.Context) (string, bool), with func(context.Context, string) context.Context) Option {
	return func(j *Jobs) { j.lookupTenant, j.withTenant = lookup, with }
}

// Status describes a job or task.
type Status struct {
	Name     string    `json:"name"`
	Kind     string    `json:"kind"` // schedule or task
	Schedule string    `json:"schedule,omitempty"`
	Next     time.Time `json:"next,omitzero"`
	Running  bool      `json:"running"`
	RunID    string    `json:"run_id,omitempty"`
	Started  time.Time `json:"started,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
	Error    string    `json:"error,omitempty"`
	Progress string    `json:"progress,omitempty"`
}

type schedule interface{ Next(time.Time) time.Time }

// every fires at multiples of d since the zero time, so all replicas agree
// on the slots.
type every time.Duration

func (e every) Next(t time.Time) time.Time {
	d := time.Duration(e)
	return t.Truncate(d).Add(d)
}

func parseSchedule(spec string) (schedule, error) {
	if rest, ok := strings.CutPrefix(spec, "@every "); ok {
		d, err := time.ParseDuration(strings.TrimSpace(rest))
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("invalid interval %q", spec)
		}
		return every(d), nil
	}
	// robfig/cron falls back to the host's zone; tegel schedules are UTC
	// unless the spec names a zone.
	if !strings.HasPrefix(spec, "CRON_TZ=") && !strings.HasPrefix(spec, "TZ=") {
		spec = "CRON_TZ=UTC " + spec
	}
	s, err := cron.ParseStandard(spec)
	if err != nil {
		return nil, fmt.Errorf("invalid schedule %q: %w", spec, err)
	}
	return s, nil
}

type job struct {
	status Status
	sched  schedule
	run    func(ctx context.Context, r *Run) error
	task   bool
}

// Jobs owns the scheduled jobs and tasks of an app.
type Jobs struct {
	app    *core.App
	cfg    Config
	store  Store
	log    *slog.Logger
	holder string

	lookupTenant func(context.Context) (string, bool)
	withTenant   func(context.Context, string) context.Context

	mu     sync.Mutex
	jobs   []*job
	byName map[string]*job
	queues map[string]*queue
	// queueNames keeps registration order.
	queueNames []string
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	started    bool
}

// New sets up jobs on app. Construct it after the database its store uses.
func New(app *core.App, opts ...Option) *Jobs {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	j := &Jobs{app: app, cfg: DefaultConfig(), store: NewMemoryStore(), log: app.Logger("jobs"), holder: hex.EncodeToString(b), byName: map[string]*job{}, queues: map[string]*queue{}}
	for _, o := range opts {
		o(j)
	}
	if err := app.Bind("jobs", &j.cfg); err != nil {
		return j
	}
	app.Hook(core.Hook{Name: "jobs", Start: j.start, Stop: j.stop})
	app.ManagementRoutes(func(r chi.Router) {
		r.Get("/jobs", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(j.Statuses())
		})
	})
	app.Command(core.Command{Name: "jobs", Usage: "list jobs and queues, or: jobs run <name>, jobs retry <queue> [item id...]", WithHooks: true, Run: j.command})
	return j
}

func (j *Jobs) add(jb *job) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.started {
		panic("jobs: " + jb.status.Name + " registered after the app started")
	}
	if _, dup := j.byName[jb.status.Name]; dup {
		j.app.AddError(fmt.Errorf("jobs: %q is registered twice", jb.status.Name))
		return
	}
	j.byName[jb.status.Name] = jb
	j.jobs = append(j.jobs, jb)
}

func (j *Jobs) addSchedule(name, spec string, fn func(context.Context) error) {
	if override, ok := j.cfg.Schedules[name]; ok {
		spec = override
	}
	jb := &job{status: Status{Name: name, Kind: "schedule", Schedule: spec}, run: func(ctx context.Context, _ *Run) error { return fn(ctx) }}
	if spec != "off" {
		s, err := parseSchedule(spec)
		if err != nil {
			j.app.AddError(fmt.Errorf("jobs: %q: %w", name, err))
		}
		jb.sched = s
	}
	j.add(jb)
}

// Every runs fn every d, at multiples of d (every 10m: :00, :10, …).
func (j *Jobs) Every(name string, d time.Duration, fn func(ctx context.Context) error) {
	j.addSchedule(name, "@every "+d.String(), fn)
}

// Cron runs fn on a standard cron schedule ("0 3 * * *"; descriptors such
// as @daily work too), in UTC unless the spec starts with CRON_TZ=.
func (j *Jobs) Cron(name, spec string, fn func(ctx context.Context) error) {
	j.addSchedule(name, spec, fn)
}

type scheduledKey struct{}

// ScheduledAt returns the slot a scheduled run is for (zero for tasks).
func ScheduledAt(ctx context.Context) time.Time {
	t, _ := ctx.Value(scheduledKey{}).(time.Time)
	return t
}

// Statuses lists all jobs and tasks in registration order. The view is
// this instance's.
func (j *Jobs) Statuses() []Status {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]Status, 0, len(j.jobs))
	for _, jb := range j.jobs {
		out = append(out, jb.status)
	}
	return out
}

func (j *Jobs) start(ctx context.Context) error {
	for name := range j.cfg.Schedules {
		if jb, ok := j.byName[name]; !ok || jb.task {
			return fmt.Errorf("jobs: schedules: no scheduled job %q", name)
		}
	}
	if s, ok := j.store.(interface{ init(context.Context) error }); ok {
		if err := s.init(ctx); err != nil {
			return fmt.Errorf("jobs store: %w", err)
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.started = true
	j.ctx, j.cancel = context.WithCancel(context.WithoutCancel(ctx))
	if !j.cfg.Scheduler || j.app.CommandName() != "serve" {
		return nil
	}
	for _, jb := range j.jobs {
		if jb.sched != nil {
			j.wg.Go(func() { j.loop(j.ctx, jb) })
		}
	}
	j.wg.Go(func() { j.cleanup(j.ctx) })
	return nil
}

func (j *Jobs) stop(ctx context.Context) error {
	j.mu.Lock()
	cancel := j.cancel
	j.mu.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()
	done := make(chan struct{})
	go func() { j.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("jobs: still running at shutdown: %w", ctx.Err())
	}
}

func (j *Jobs) cleanup(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			if err := j.store.DeleteExpired(ctx, now); err != nil {
				j.log.WarnContext(ctx, "deleting expired leases", "err", err)
			}
		}
	}
}

func (j *Jobs) loop(base context.Context, jb *job) {
	for {
		next := jb.sched.Next(time.Now())
		j.mu.Lock()
		jb.status.Next = next
		j.mu.Unlock()
		timer := time.NewTimer(time.Until(next))
		select {
		case <-base.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		// Claim the slot: exactly one replica runs it. The claim outlives
		// the slot long enough for replicas with skewed clocks to see it.
		slot := fmt.Sprintf("slot:%s:%d", jb.status.Name, next.UnixMilli())
		ok, err := j.store.Acquire(base, slot, j.holder, time.Now(), next.Add(10*time.Minute))
		if err != nil {
			j.log.ErrorContext(base, "claiming schedule slot", "job", jb.status.Name, "err", err)
			continue
		}
		if !ok {
			continue
		}
		ctx := context.WithValue(base, scheduledKey{}, next)
		switch err := j.execute(ctx, jb, newRunID()); {
		case errors.Is(err, ErrRunning):
			j.log.WarnContext(ctx, "skipping run: previous run still going", "job", jb.status.Name)
		case err != nil:
			// The slot is spent: record the skipped run where Status shows it.
			j.log.ErrorContext(ctx, "skipping run", "job", jb.status.Name, "err", err)
			j.mu.Lock()
			jb.status.RunID, jb.status.Started, jb.status.Finished, jb.status.Error, jb.status.Progress = "", time.Time{}, time.Now().UTC(), err.Error(), ""
			j.mu.Unlock()
		}
	}
}

func newRunID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// execute runs jb now in the calling goroutine, holding its run lease.
func (j *Jobs) execute(ctx context.Context, jb *job, runID string) error {
	release, lost, err := j.lock(ctx, jb)
	if err != nil {
		return err
	}
	defer release()
	j.runLocked(ctx, jb, runID, lost)
	return nil
}

// ErrLeaseLost cancels a run whose lease another holder took over (after
// a long pause or a store outage): it may be running elsewhere now.
var ErrLeaseLost = errors.New("jobs: run lease lost")

// lock marks jb running here and takes its run lease, renewed until the
// returned release is called. lost closes if a renewal finds the lease
// held by someone else.
func (j *Jobs) lock(ctx context.Context, jb *job) (release func(), lost <-chan struct{}, err error) {
	j.mu.Lock()
	if jb.status.Running {
		j.mu.Unlock()
		return nil, nil, ErrRunning
	}
	jb.status.Running = true
	j.mu.Unlock()
	unmark := func() {
		j.mu.Lock()
		jb.status.Running = false
		j.mu.Unlock()
	}

	key := "run:" + jb.status.Name
	ttl := j.cfg.LeaseTTL
	ok, err := j.store.Acquire(ctx, key, j.holder, time.Now(), time.Now().Add(ttl))
	if err != nil || !ok {
		unmark()
		if err != nil {
			return nil, nil, fmt.Errorf("jobs: locking %s: %w", jb.status.Name, err)
		}
		return nil, nil, ErrRunning
	}
	stop := make(chan struct{})
	renewed := make(chan struct{})
	lostCh := make(chan struct{})
	go func() {
		defer close(renewed)
		t := time.NewTicker(ttl / 3)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				ok, err := j.store.Acquire(context.WithoutCancel(ctx), key, j.holder, time.Now(), time.Now().Add(ttl))
				if err != nil {
					// The store is down: keep running, the lease may still hold.
					j.log.WarnContext(ctx, "renewing job lease", "job", jb.status.Name, "err", err)
					continue
				}
				if !ok {
					j.log.ErrorContext(ctx, "job lease lost; cancelling the run", "job", jb.status.Name)
					close(lostCh)
					return
				}
			}
		}
	}()
	return func() {
		close(stop)
		<-renewed
		if err := j.store.Release(context.WithoutCancel(ctx), key, j.holder); err != nil {
			j.log.WarnContext(ctx, "releasing job lease", "job", jb.status.Name, "err", err)
		}
		unmark()
	}, lostCh, nil
}

func (j *Jobs) runLocked(ctx context.Context, jb *job, runID string, lost <-chan struct{}) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		select {
		case <-lost:
			cancel(ErrLeaseLost)
		case <-ctx.Done():
		}
	}()
	j.mu.Lock()
	jb.status.RunID, jb.status.Started, jb.status.Finished, jb.status.Error, jb.status.Progress = runID, time.Now().UTC(), time.Time{}, "", ""
	j.mu.Unlock()
	log := j.log.With("job", jb.status.Name, "run_id", runID)
	log.InfoContext(ctx, "job started")
	r := &Run{ID: runID, j: j, jb: jb}
	err := func() (err error) {
		defer func() {
			if v := recover(); v != nil {
				err = fmt.Errorf("panic: %v", v)
			}
		}()
		return jb.run(ctx, r)
	}()
	j.mu.Lock()
	jb.status.Finished = time.Now().UTC()
	if err != nil {
		jb.status.Error = err.Error()
	}
	took := jb.status.Finished.Sub(jb.status.Started)
	j.mu.Unlock()
	if err != nil {
		log.ErrorContext(ctx, "job failed", "err", err, "took", took)
		return
	}
	log.InfoContext(ctx, "job finished", "took", took)
}

// Run is one execution of a task.
type Run struct {
	ID string
	j  *Jobs
	jb *job
}

// Progress reports what the run is doing, shown in its Status.
func (r *Run) Progress(msg string) {
	r.j.mu.Lock()
	defer r.j.mu.Unlock()
	r.jb.status.Progress = msg
}

// Task is a background job started on demand, e.g. from an API call.
type Task[T any] struct {
	j  *Jobs
	jb *job
	fn func(ctx context.Context, r *Run, arg T) error
}

// NewTask registers a task. At most one run of it is active at a time,
// across replicas when the store is shared.
func NewTask[T any](j *Jobs, name string, fn func(ctx context.Context, r *Run, arg T) error) *Task[T] {
	t := &Task[T]{j: j, fn: fn, jb: &job{status: Status{Name: name, Kind: "task"}, task: true}}
	j.add(t.jb)
	return t
}

// Start runs the task in the background with arg and returns the run ID,
// or ErrRunning. The run is cancelled when the app stops, which waits for
// it.
func (t *Task[T]) Start(ctx context.Context, arg T) (string, error) { //nolint:contextcheck // runs belong to the app, not the request
	j := t.j
	j.mu.Lock()
	base := j.ctx
	j.mu.Unlock()
	if base == nil {
		return "", errors.New("jobs: task started before the app started")
	}
	release, lost, err := j.lock(ctx, t.jb)
	if err != nil {
		return "", err
	}
	runID := newRunID()
	t.jb.run = func(ctx context.Context, r *Run) error { return t.fn(ctx, r, arg) }
	j.wg.Go(func() {
		defer release()
		// The run outlives the caller's request: it belongs to the app.
		j.runLocked(base, t.jb, runID, lost)
	})
	return runID, nil
}

// Status returns the task's status on this instance.
func (t *Task[T]) Status() Status {
	t.j.mu.Lock()
	defer t.j.mu.Unlock()
	return t.jb.status
}

func (j *Jobs) command(ctx context.Context, args []string) error {
	out := j.app.Stdout()
	if len(args) == 0 {
		for _, s := range j.Statuses() {
			_, _ = fmt.Fprintf(out, "%-24s %-8s %s\n", s.Name, s.Kind, s.Schedule)
		}
		return j.listQueues(ctx)
	}
	if len(args) >= 2 && args[0] == "retry" {
		return j.retry(ctx, args[1], args[2:])
	}
	if len(args) != 2 || args[0] != "run" {
		return errors.New("usage: jobs [run <name> | retry <queue> [item id...]]")
	}
	j.mu.Lock()
	jb, ok := j.byName[args[1]]
	j.mu.Unlock()
	if !ok || jb.task {
		names := []string{}
		for _, s := range j.Statuses() {
			if s.Kind == "schedule" {
				names = append(names, s.Name)
			}
		}
		slices.Sort(names)
		return fmt.Errorf("no scheduled job %q (have: %s)", args[1], strings.Join(names, ", "))
	}
	if err := j.execute(ctx, jb, newRunID()); err != nil {
		return err
	}
	if e := jb.status.Error; e != "" {
		return errors.New(e)
	}
	_, _ = io.WriteString(out, "ok\n")
	return nil
}

func (j *Jobs) listQueues(ctx context.Context) error {
	j.mu.Lock()
	names := slices.Clone(j.queueNames)
	j.mu.Unlock()
	for _, name := range names {
		s, err := j.queues[name].stats(ctx)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(j.app.Stdout(), "%-24s %-8s pending=%d done=%d dead=%d\n", name, "queue", s.Pending, s.Done, s.Dead)
	}
	return nil
}

func (j *Jobs) retry(ctx context.Context, name string, ids []string) error {
	j.mu.Lock()
	q, ok := j.queues[name]
	names := slices.Clone(j.queueNames)
	j.mu.Unlock()
	if !ok {
		slices.Sort(names)
		return fmt.Errorf("no queue %q (have: %s)", name, strings.Join(names, ", "))
	}
	n, err := q.retryDead(ctx, ids...)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(j.app.Stdout(), "%d item(s) retried\n", n)
	return nil
}
