package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
)

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// `app migrate` creates the jobs tables on a fresh database: the queue's
// table check must not run before it.
func TestMigrateCommandOnAFreshDatabase(t *testing.T) {
	var out strings.Builder
	app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"migrate"}), core.WithStdout(&out)))
	d := sqlite.New(app, sqlite.WithPath(dbPath(t)))
	migrate.New(app, d, migrate.MustMerge(jobs.Migrations), migrate.WithOnStart(false))
	j := jobs.New(app)
	jobs.NewQueue(j, d, "q", func(context.Context, jobs.Item[mail]) error { return nil })
	if err := app.RunContext(context.Background()); err != nil {
		t.Fatalf("migrate on a fresh database: %v", err)
	}
	if !strings.Contains(out.String(), "applied 1 migration(s)") {
		t.Fatalf("output: %q", out.String())
	}
}

func TestEveryRunsUntilStop(t *testing.T) {
	app := tegeltest.New(t)
	j := jobs.New(app)
	var runs atomic.Int32
	j.Every("tick", 20*time.Millisecond, func(ctx context.Context) error {
		if jobs.ScheduledAt(ctx).IsZero() {
			t.Error("no scheduled time in context")
		}
		runs.Add(1)
		return nil
	})
	tegeltest.Start(t, app)
	eventually(t, "3 runs", func() bool { return runs.Load() >= 3 })
	if err := app.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	after := runs.Load()
	time.Sleep(60 * time.Millisecond)
	if runs.Load() != after {
		t.Fatal("ran after stop")
	}
}

type slotCounter struct {
	mu    sync.Mutex
	slots map[int64]int
}

func (s *slotCounter) record(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.slots[jobs.ScheduledAt(ctx).UnixMilli()]++
	return nil
}

func (s *slotCounter) count() (slots, runs int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.slots {
		runs += n
	}
	return len(s.slots), runs
}

func TestReplicasRunEachSlotOnce(t *testing.T) {
	path := t.TempDir() + "/jobs.db"
	counter := &slotCounter{slots: map[int64]int{}}
	for range 3 {
		app := tegeltest.New(t)
		d := sqlite.New(app, sqlite.WithPath(path))
		migrate.New(app, d, migrate.MustMerge(jobs.Migrations))
		j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(d)))
		j.Every("sync", 30*time.Millisecond, counter.record)
		tegeltest.Start(t, app)
	}
	eventually(t, "5 slots", func() bool { s, _ := counter.count(); return s >= 5 })
	if slots, runs := counter.count(); slots != runs {
		t.Fatalf("%d runs for %d slots: a slot ran twice", runs, slots)
	}
}

func TestCronAndConfigOverrides(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_JOBS_SCHEDULES=nightly=@every 20ms,noisy=off"))
	j := jobs.New(app)
	var nightly, noisy atomic.Int32
	j.Cron("nightly", "0 3 * * *", func(context.Context) error { nightly.Add(1); return nil })
	j.Every("noisy", 10*time.Millisecond, func(context.Context) error { noisy.Add(1); return nil })
	tegeltest.Start(t, app)
	eventually(t, "nightly overridden", func() bool { return nightly.Load() >= 2 })
	if noisy.Load() != 0 {
		t.Fatal("disabled job ran")
	}
}

func TestInvalidSchedulesAreConfigErrors(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_JOBS_SCHEDULES=b=every tuesday"))
	j := jobs.New(app)
	j.Cron("a", "61 * * * *", func(context.Context) error { return nil })
	j.Every("b", time.Minute, func(context.Context) error { return nil })
	j.Every("a", time.Minute, func(context.Context) error { return nil })
	err := app.Start(context.Background())
	for _, want := range []string{`"a"`, "every tuesday", "twice"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

func TestUnknownScheduleOverrideFailsStart(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_JOBS_SCHEDULES=nightyl=off"))
	jobs.New(app).Cron("nightly", "@daily", func(context.Context) error { return nil })
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "nightyl") {
		t.Fatalf("err %v", err)
	}
}

type scanArgs struct {
	Path string `json:"path"`
}

func TestTaskStatusOverlapAndProgress(t *testing.T) {
	app := tegeltest.New(t)
	j := jobs.New(app)
	release := make(chan struct{})
	scan := jobs.NewTask(j, "scan", func(_ context.Context, run *jobs.Run, a scanArgs) error {
		run.Progress("scanning " + a.Path)
		<-release
		if a.Path == "/bad" {
			return errors.New("disk on fire")
		}
		return nil
	})
	tegeltest.Start(t, app)
	ctx := context.Background()

	id, err := scan.Start(ctx, scanArgs{Path: "/data"})
	if err != nil || id == "" {
		t.Fatalf("start: %q %v", id, err)
	}
	eventually(t, "progress", func() bool { return scan.Status().Progress == "scanning /data" })
	if st := scan.Status(); !st.Running || st.RunID != id {
		t.Fatalf("status %+v", st)
	}
	if _, err := scan.Start(ctx, scanArgs{}); !errors.Is(err, jobs.ErrRunning) {
		t.Fatalf("overlap: %v", err)
	}
	release <- struct{}{}
	eventually(t, "finished", func() bool { return !scan.Status().Running })
	if st := scan.Status(); st.Error != "" || st.Finished.IsZero() {
		t.Fatalf("status %+v", st)
	}

	if _, err := scan.Start(ctx, scanArgs{Path: "/bad"}); err != nil {
		t.Fatal(err)
	}
	release <- struct{}{}
	eventually(t, "failed", func() bool { return scan.Status().Error == "disk on fire" })
}

func TestTaskPanicIsAFailedRun(t *testing.T) {
	app := tegeltest.New(t)
	j := jobs.New(app)
	boom := jobs.NewTask(j, "boom", func(context.Context, *jobs.Run, struct{}) error { panic("kaboom") })
	tegeltest.Start(t, app)
	if _, err := boom.Start(context.Background(), struct{}{}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "failed", func() bool { return strings.Contains(boom.Status().Error, "kaboom") })
}

func TestTaskOverlapAcrossReplicas(t *testing.T) {
	path := t.TempDir() + "/jobs.db"
	var tasks []*jobs.Task[struct{}]
	for range 2 {
		app := tegeltest.New(t)
		d := sqlite.New(app, sqlite.WithPath(path))
		migrate.New(app, d, migrate.MustMerge(jobs.Migrations))
		j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(d)))
		tasks = append(tasks, jobs.NewTask(j, "rebuild", func(ctx context.Context, _ *jobs.Run, _ struct{}) error { <-ctx.Done(); return nil }))
		tegeltest.Start(t, app)
	}
	if _, err := tasks[0].Start(context.Background(), struct{}{}); err != nil {
		t.Fatal(err)
	}
	if _, err := tasks[1].Start(context.Background(), struct{}{}); !errors.Is(err, jobs.ErrRunning) {
		t.Fatalf("other replica: %v", err)
	}
}

func TestStopCancelsAndWaitsForRunningTasks(t *testing.T) {
	app := tegeltest.New(t)
	j := jobs.New(app)
	var cancelled atomic.Bool
	started := make(chan struct{})
	long := jobs.NewTask(j, "long", func(ctx context.Context, _ *jobs.Run, _ struct{}) error {
		close(started)
		<-ctx.Done()
		time.Sleep(20 * time.Millisecond)
		cancelled.Store(true)
		return ctx.Err()
	})
	tegeltest.Start(t, app)
	_, _ = long.Start(context.Background(), struct{}{})
	<-started
	if err := app.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !cancelled.Load() {
		t.Fatal("Stop returned before the task finished")
	}
}

func TestStartBeforeAppStartFails(t *testing.T) {
	app := tegeltest.New(t)
	j := jobs.New(app)
	task := jobs.NewTask(j, "t", func(context.Context, *jobs.Run, struct{}) error { return nil })
	if _, err := task.Start(context.Background(), struct{}{}); err == nil {
		t.Fatal("expected error")
	}
}

func TestManagementEndpointAndRunCommand(t *testing.T) {
	app := tegeltest.New(t)
	j := jobs.New(app)
	j.Cron("report", "0 3 * * *", func(context.Context) error { return errors.New("no data") })
	jobs.NewTask(j, "scan", func(context.Context, *jobs.Run, struct{}) error { return nil })
	srv := tegeltest.Start(t, app)

	res := srv.GetManagement("/jobs")
	var list []jobs.Status
	if err := json.Unmarshal([]byte(res.Body), &list); err != nil || len(list) != 2 {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if list[0].Name != "report" || list[0].Schedule != "0 3 * * *" || list[0].Next.IsZero() || list[1].Name != "scan" {
		t.Fatalf("%+v", list)
	}

	var out strings.Builder
	cmd := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"jobs", "run", "report"}), core.WithStdout(&out)))
	jc := jobs.New(cmd)
	var ran atomic.Bool
	jc.Cron("report", "0 3 * * *", func(context.Context) error { ran.Store(true); return nil })
	if err := cmd.RunContext(context.Background()); err != nil || !ran.Load() {
		t.Fatalf("run command: %v ran=%v", err, ran.Load())
	}
	bad := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"jobs", "run", "nope"})))
	jobs.New(bad)
	if err := bad.RunContext(context.Background()); err == nil {
		t.Fatal("unknown job must fail")
	}
}

func TestDisabledSchedulerStillRunsTasks(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_JOBS_SCHEDULER=false"))
	j := jobs.New(app)
	var ticks atomic.Int32
	j.Every("tick", 10*time.Millisecond, func(context.Context) error { ticks.Add(1); return nil })
	done := make(chan struct{})
	task := jobs.NewTask(j, "t", func(context.Context, *jobs.Run, struct{}) error { close(done); return nil })
	tegeltest.Start(t, app)
	_, _ = task.Start(context.Background(), struct{}{})
	<-done
	time.Sleep(40 * time.Millisecond)
	if ticks.Load() != 0 {
		t.Fatal("scheduler should be off")
	}
}

// stealingStore loses every lease on its first renewal, as if another
// replica took it over after a long pause.
type stealingStore struct {
	*jobs.MemoryStore
	mu   sync.Mutex
	held map[string]bool
}

func (s *stealingStore) Acquire(ctx context.Context, key, holder string, now, until time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held[key] {
		return false, nil
	}
	s.held[key] = true
	return true, nil
}

func (s *stealingStore) Release(context.Context, string, string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.held)
	return nil
}

// A run whose lease is lost is cancelled: another replica may run it now.
func TestLostLeaseCancelsTheRun(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_JOBS_LEASE_TTL=1s"))
	j := jobs.New(app, jobs.WithStore(&stealingStore{MemoryStore: jobs.NewMemoryStore(), held: map[string]bool{}}))
	task := jobs.NewTask(j, "long", func(ctx context.Context, _ *jobs.Run, _ struct{}) error {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(5 * time.Second):
			return nil
		}
	})
	tegeltest.Start(t, app)
	if _, err := task.Start(context.Background(), struct{}{}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "cancelled", func() bool { return strings.Contains(task.Status().Error, "lease") })
}

// failingRunLeaseStore claims schedule slots but can't take run leases,
// as during a database failover.
type failingRunLeaseStore struct{ *jobs.MemoryStore }

func (s failingRunLeaseStore) Acquire(ctx context.Context, key, holder string, now, until time.Time) (bool, error) {
	if strings.HasPrefix(key, "run:") {
		return false, errors.New("connection reset")
	}
	return s.MemoryStore.Acquire(ctx, key, holder, now, until)
}

// A scheduled run skipped because its lease couldn't be taken shows up in
// the job's status instead of vanishing.
func TestSkippedScheduledRunIsRecorded(t *testing.T) {
	app := tegeltest.New(t)
	j := jobs.New(app, jobs.WithStore(failingRunLeaseStore{jobs.NewMemoryStore()}))
	var runs atomic.Int32
	j.Every("tick", 20*time.Millisecond, func(context.Context) error { runs.Add(1); return nil })
	tegeltest.Start(t, app)
	eventually(t, "error in status", func() bool {
		for _, s := range j.Statuses() {
			if s.Name == "tick" && strings.Contains(s.Error, "connection reset") && !s.Finished.IsZero() {
				return true
			}
		}
		return false
	})
	if n := runs.Load(); n != 0 {
		t.Fatalf("%d runs without a lease", n)
	}
}
