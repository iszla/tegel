package jobs_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
)

type mail struct {
	To string `json:"to"`
}

// The tests' own tenant key: jobs reads tenants only through the hook.
type tenantKey struct{}

func withTenant(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, tenantKey{}, id)
}

func lookupTenant(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(tenantKey{}).(string)
	return id, ok && id != ""
}

var fastQueue = []jobs.QueueOption{jobs.PollInterval(5 * time.Millisecond), jobs.Backoff(time.Millisecond, 5*time.Millisecond)}

type queueEnv struct {
	t    *testing.T
	app  *core.App
	db   *db.DB
	jobs *jobs.Jobs
}

func newQueueEnv(t *testing.T, path string) *queueEnv {
	t.Helper()
	app := tegeltest.New(t)
	d := sqlite.New(app, sqlite.WithPath(path))
	migrate.New(app, d, migrate.MustMerge(jobs.Migrations))
	return &queueEnv{t: t, app: app, db: d, jobs: jobs.New(app, jobs.WithTenant(lookupTenant, withTenant))}
}

func (e *queueEnv) enqueue(ctx context.Context, q *jobs.Queue[mail], m mail, opts ...jobs.EnqueueOption) string {
	e.t.Helper()
	var id string
	if err := e.db.Tx(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = q.Enqueue(ctx, tx, m, opts...)
		return err
	}); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func dbPath(t *testing.T) string { return filepath.Join(t.TempDir(), "jobs.db") }

func TestQueueRunsCommittedItemsWithTheirTenant(t *testing.T) {
	e := newQueueEnv(t, dbPath(t))
	got := make(chan jobs.Item[mail], 4)
	q := jobs.NewQueue(e.jobs, e.db, "mail.send", func(ctx context.Context, it jobs.Item[mail]) error {
		if tn, _ := lookupTenant(ctx); tn != it.Tenant {
			t.Errorf("ctx tenant %q, item %q", tn, it.Tenant)
		}
		got <- it
		return nil
	}, fastQueue...)
	tegeltest.Start(t, e.app)

	ctx := withTenant(context.Background(), "acme")
	rolledBack := errors.New("roll back")
	if err := e.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := q.Enqueue(ctx, tx, mail{To: "lost"}); err != nil {
			return err
		}
		return rolledBack
	}); !errors.Is(err, rolledBack) {
		t.Fatal(err)
	}
	id := e.enqueue(ctx, q, mail{To: "anna"})
	it := <-got
	if it.ID != id || it.Args.To != "anna" || it.Attempt != 1 || it.Tenant != "acme" || it.Enqueued.IsZero() {
		t.Fatalf("item %+v", it)
	}
	e.enqueue(context.Background(), q, mail{To: "no tenant"})
	if it := <-got; it.Tenant != "" || it.Args.To != "no tenant" {
		t.Fatalf("item %+v", it)
	}
	select {
	case it := <-got:
		t.Fatalf("rolled back item ran: %+v", it)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestQueueRetriesWithBackoffThenDies(t *testing.T) {
	e := newQueueEnv(t, dbPath(t))
	var mu sync.Mutex
	attempts := map[string][]time.Time{}
	q := jobs.NewQueue(e.jobs, e.db, "flaky", func(_ context.Context, it jobs.Item[mail]) error {
		mu.Lock()
		attempts[it.Args.To] = append(attempts[it.Args.To], time.Now())
		n := len(attempts[it.Args.To])
		mu.Unlock()
		switch {
		case it.Args.To == "permanent":
			return jobs.Permanent(errors.New("no such mailbox"))
		case it.Args.To == "ok-on-3" && n == 3:
			return nil
		case it.Args.To == "panics":
			panic("boom")
		}
		return errors.New("try again")
	}, append(fastQueue, jobs.MaxAttempts(3), jobs.Backoff(20*time.Millisecond, 40*time.Millisecond))...)
	tegeltest.Start(t, e.app)
	ctx := context.Background()
	for _, to := range []string{"ok-on-3", "always", "permanent", "panics"} {
		e.enqueue(ctx, q, mail{To: to})
	}
	eventually(t, "all settled", func() bool {
		s, err := q.Stats(ctx)
		return err == nil && s.Done == 1 && s.Dead == 3
	})
	mu.Lock()
	defer mu.Unlock()
	for to, want := range map[string]int{"ok-on-3": 3, "always": 3, "permanent": 1, "panics": 3} {
		if len(attempts[to]) != want {
			t.Errorf("%s: %d attempts, want %d", to, len(attempts[to]), want)
		}
	}
	// Backoff with jitter: at least half the minimum between attempts.
	for i := 1; i < len(attempts["always"]); i++ {
		if gap := attempts["always"][i].Sub(attempts["always"][i-1]); gap < 10*time.Millisecond {
			t.Errorf("retry %d after %v: no backoff", i, gap)
		}
	}
}

func TestRetryDeadItems(t *testing.T) {
	e := newQueueEnv(t, dbPath(t))
	var fail atomic.Bool
	fail.Store(true)
	var runs atomic.Int32
	q := jobs.NewQueue(e.jobs, e.db, "retry", func(context.Context, jobs.Item[mail]) error {
		runs.Add(1)
		if fail.Load() {
			return jobs.Permanent(errors.New("down"))
		}
		return nil
	}, fastQueue...)
	tegeltest.Start(t, e.app)
	ctx := context.Background()
	id := e.enqueue(ctx, q, mail{To: "a"})
	e.enqueue(ctx, q, mail{To: "b"})
	eventually(t, "dead", func() bool { s, _ := q.Stats(ctx); return s.Dead == 2 })
	fail.Store(false)
	if n, err := q.RetryDead(ctx, id); err != nil || n != 1 {
		t.Fatalf("retry one: %d %v", n, err)
	}
	eventually(t, "one done", func() bool { s, _ := q.Stats(ctx); return s.Done == 1 && s.Dead == 1 })
	if n, err := q.RetryDead(ctx); err != nil || n != 1 {
		t.Fatalf("retry all: %d %v", n, err)
	}
	eventually(t, "all done", func() bool { s, _ := q.Stats(ctx); return s.Done == 2 })
	if runs.Load() != 4 {
		t.Fatalf("%d runs", runs.Load())
	}
}

// Two dead items with one key can't both wait again: retrying all of them
// retries the newest and leaves the older one dead instead of failing.
func TestRetryAllDeadRetriesTheNewestPerKey(t *testing.T) {
	e := newQueueEnv(t, dbPath(t))
	var fail atomic.Bool
	fail.Store(true)
	var mu sync.Mutex
	var ran []string
	q := jobs.NewQueue(e.jobs, e.db, "twins", func(_ context.Context, it jobs.Item[mail]) error {
		if fail.Load() {
			return jobs.Permanent(errors.New("down"))
		}
		mu.Lock()
		ran = append(ran, it.Args.To)
		mu.Unlock()
		return nil
	}, fastQueue...)
	tegeltest.Start(t, e.app)
	ctx := context.Background()
	e.enqueue(ctx, q, mail{To: "old"}, jobs.Key("sync:42"))
	eventually(t, "first dead", func() bool { s, _ := q.Stats(ctx); return s.Dead == 1 })
	e.enqueue(ctx, q, mail{To: "new"}, jobs.Key("sync:42"))
	eventually(t, "both dead", func() bool { s, _ := q.Stats(ctx); return s.Dead == 2 })
	fail.Store(false)
	if n, err := q.RetryDead(ctx); err != nil || n != 1 {
		t.Fatalf("retry all: %d %v", n, err)
	}
	eventually(t, "newest done", func() bool { s, _ := q.Stats(ctx); return s.Done == 1 && s.Dead == 1 })
	mu.Lock()
	defer mu.Unlock()
	if len(ran) != 1 || ran[0] != "new" {
		t.Fatalf("ran %v", ran)
	}
}

func TestKeyDeduplicatesPendingItemsPerTenant(t *testing.T) {
	e := newQueueEnv(t, dbPath(t))
	release := make(chan struct{})
	var runs atomic.Int32
	q := jobs.NewQueue(e.jobs, e.db, "dedup", func(context.Context, jobs.Item[mail]) error {
		runs.Add(1)
		<-release
		return nil
	}, fastQueue...)
	tegeltest.Start(t, e.app)
	acme, globex := withTenant(context.Background(), "acme"), withTenant(context.Background(), "globex")
	later := jobs.At(time.Now().Add(time.Hour))
	first := e.enqueue(acme, q, mail{To: "a"}, jobs.Key("digest"), later)
	if again := e.enqueue(acme, q, mail{To: "b"}, jobs.Key("digest"), later); again != first {
		t.Fatalf("duplicate got a new item %s, want %s", again, first)
	}
	if other := e.enqueue(globex, q, mail{To: "c"}, jobs.Key("digest"), later); other == first {
		t.Fatal("another tenant's key collided")
	}
	if s, _ := q.Stats(acme); s.Pending != 2 {
		t.Fatalf("stats %+v", s)
	}
	close(release)
	// A key is free again once its item ran.
	now := e.enqueue(acme, q, mail{To: "d"}, jobs.Key("now"))
	eventually(t, "ran", func() bool { s, _ := q.Stats(acme); return s.Done == 1 })
	if next := e.enqueue(acme, q, mail{To: "e"}, jobs.Key("now")); next == now {
		t.Fatal("finished item still holds its key")
	}
}

func TestAtDelaysAnItem(t *testing.T) {
	e := newQueueEnv(t, dbPath(t))
	ran := make(chan time.Time, 1)
	q := jobs.NewQueue(e.jobs, e.db, "later", func(context.Context, jobs.Item[mail]) error {
		ran <- time.Now()
		return nil
	}, fastQueue...)
	tegeltest.Start(t, e.app)
	when := time.Now().Add(80 * time.Millisecond)
	e.enqueue(context.Background(), q, mail{}, jobs.At(when))
	if got := <-ran; got.Before(when) {
		t.Fatalf("ran %v early", when.Sub(got))
	}
}

func TestReplicasRunEachItemOnce(t *testing.T) {
	path := dbPath(t)
	var mu sync.Mutex
	seen := map[string]int{}
	var queues []*jobs.Queue[mail]
	var envs []*queueEnv
	for range 3 {
		e := newQueueEnv(t, path)
		queues = append(queues, jobs.NewQueue(e.jobs, e.db, "send", func(_ context.Context, it jobs.Item[mail]) error {
			mu.Lock()
			seen[it.ID]++
			mu.Unlock()
			time.Sleep(time.Millisecond)
			return nil
		}, append(fastQueue, jobs.Concurrency(3))...))
		tegeltest.Start(t, e.app)
		envs = append(envs, e)
	}
	ctx := context.Background()
	for i := range 60 {
		envs[i%3].enqueue(ctx, queues[i%3], mail{})
	}
	eventually(t, "all done", func() bool { s, _ := queues[0].Stats(ctx); return s.Done == 60 })
	mu.Lock()
	defer mu.Unlock()
	for id, n := range seen {
		if n != 1 {
			t.Errorf("%s ran %d times", id, n)
		}
	}
	if len(seen) != 60 {
		t.Fatalf("%d items ran", len(seen))
	}
}

func TestExpiredLockIsClaimedAgain(t *testing.T) {
	path := dbPath(t)
	// The first replica takes the item and never finishes it, as if it
	// crashed; its handler ignores cancellation.
	stuck := newQueueEnv(t, path)
	hold := make(chan struct{})
	taken := make(chan struct{}, 1)
	q1 := jobs.NewQueue(stuck.jobs, stuck.db, "work", func(context.Context, jobs.Item[mail]) error {
		taken <- struct{}{}
		<-hold
		return nil
	}, append(fastQueue, jobs.Timeout(10*time.Millisecond), jobs.Concurrency(1))...)
	tegeltest.Start(t, stuck.app)
	t.Cleanup(func() { close(hold) }) // runs before the app's stop
	stuck.enqueue(context.Background(), q1, mail{})
	<-taken

	other := newQueueEnv(t, path)
	got := make(chan int, 1)
	jobs.NewQueue(other.jobs, other.db, "work", func(_ context.Context, it jobs.Item[mail]) error {
		got <- it.Attempt
		return nil
	}, fastQueue...)
	tegeltest.Start(t, other.app)
	select {
	case n := <-got:
		if n != 2 {
			t.Fatalf("attempt %d", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("expired lock never reclaimed")
	}
}

// An item whose worker crashed is reclaimed; past its MaxAge it is dead
// instead of run again, even with no attempt limit.
func TestReclaimedItemPastMaxAgeIsDead(t *testing.T) {
	path := dbPath(t)
	opts := append(slices.Clone(fastQueue), jobs.MaxAttempts(0), jobs.MaxAge(15*time.Millisecond), jobs.Timeout(10*time.Millisecond), jobs.Concurrency(1))
	stuck := newQueueEnv(t, path)
	hold := make(chan struct{})
	taken := make(chan struct{}, 1)
	q1 := jobs.NewQueue(stuck.jobs, stuck.db, "work", func(context.Context, jobs.Item[mail]) error {
		taken <- struct{}{}
		<-hold
		return nil
	}, opts...)
	tegeltest.Start(t, stuck.app)
	t.Cleanup(func() { close(hold) }) // runs before the app's stop
	stuck.enqueue(context.Background(), q1, mail{})
	<-taken

	other := newQueueEnv(t, path)
	var runs atomic.Int32
	q2 := jobs.NewQueue(other.jobs, other.db, "work", func(context.Context, jobs.Item[mail]) error {
		runs.Add(1)
		return nil
	}, opts...)
	tegeltest.Start(t, other.app)
	ctx := context.Background()
	eventually(t, "dead", func() bool { s, _ := q2.Stats(ctx); return s.Dead == 1 })
	if n := runs.Load(); n != 0 {
		t.Fatalf("ran %d times past its max age", n)
	}
}

func TestPruneDeletesOldFinishedItems(t *testing.T) {
	e := newQueueEnv(t, dbPath(t))
	q := jobs.NewQueue(e.jobs, e.db, "old", func(_ context.Context, it jobs.Item[mail]) error {
		if it.Args.To == "dead" {
			return jobs.Permanent(errors.New("x"))
		}
		return nil
	}, append(fastQueue, jobs.Retention(time.Hour))...)
	tegeltest.Start(t, e.app)
	ctx := context.Background()
	e.enqueue(ctx, q, mail{To: "ok"})
	e.enqueue(ctx, q, mail{To: "dead"})
	e.enqueue(ctx, q, mail{To: "pending"}, jobs.At(time.Now().Add(24*time.Hour)))
	eventually(t, "settled", func() bool { s, _ := q.Stats(ctx); return s.Done == 1 && s.Dead == 1 })
	if n, err := q.Prune(ctx); err != nil || n != 0 {
		t.Fatalf("fresh prune %d %v", n, err)
	}
	jobs.SetQueueClock(q, func() time.Time { return time.Now().Add(2 * time.Hour) })
	if n, err := q.Prune(ctx); err != nil || n != 2 {
		t.Fatalf("prune %d %v", n, err)
	}
	if s, _ := q.Stats(ctx); s.Pending != 1 || s.Done+s.Dead != 0 {
		t.Fatalf("stats %+v", s)
	}
}

func TestMaxAgeEndsRetries(t *testing.T) {
	e := newQueueEnv(t, dbPath(t))
	var runs atomic.Int32
	q := jobs.NewQueue(e.jobs, e.db, "aging", func(context.Context, jobs.Item[mail]) error {
		runs.Add(1)
		return errors.New("down")
	}, append(fastQueue, jobs.MaxAttempts(0), jobs.MaxAge(30*time.Millisecond), jobs.Backoff(10*time.Millisecond, 10*time.Millisecond))...)
	tegeltest.Start(t, e.app)
	ctx := context.Background()
	e.enqueue(ctx, q, mail{})
	eventually(t, "dead", func() bool { s, _ := q.Stats(ctx); return s.Dead == 1 })
	if n := runs.Load(); n < 2 || n > 6 {
		t.Fatalf("%d runs within 30ms of retries every ~10ms", n)
	}
}

func TestStopReleasesRunningItems(t *testing.T) {
	path := dbPath(t)
	e := newQueueEnv(t, path)
	started := make(chan struct{})
	q := jobs.NewQueue(e.jobs, e.db, "slow", func(ctx context.Context, _ jobs.Item[mail]) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}, fastQueue...)
	tegeltest.Start(t, e.app)
	e.enqueue(context.Background(), q, mail{})
	<-started
	if err := e.app.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	next := newQueueEnv(t, path)
	got := make(chan int, 1)
	jobs.NewQueue(next.jobs, next.db, "slow", func(_ context.Context, it jobs.Item[mail]) error {
		got <- it.Attempt
		return nil
	}, fastQueue...)
	tegeltest.Start(t, next.app)
	// Shutdown is not the item's fault: the attempt doesn't count, and it
	// runs again at once.
	select {
	case n := <-got:
		if n != 1 {
			t.Fatalf("attempt %d", n)
		}
	case <-time.After(time.Second):
		t.Fatal("released item not run again")
	}
}

func TestQueueSetupErrors(t *testing.T) {
	app := tegeltest.New(t)
	d := sqlite.New(app, sqlite.WithPath(dbPath(t)))
	migrate.New(app, d, migrate.MustMerge(jobs.Migrations))
	j := jobs.New(app)
	h := func(context.Context, jobs.Item[mail]) error { return nil }
	jobs.NewQueue(j, d, "twice", h)
	jobs.NewQueue(j, d, "twice", h)
	jobs.NewQueue(j, nil, "nodb", h)
	jobs.NewQueue(j, d, "badconc", h, jobs.Concurrency(0))
	err := app.Start(context.Background())
	for _, want := range []string{"twice", "nodb", "badconc"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

func TestEnqueueWithoutTransaction(t *testing.T) {
	e := newQueueEnv(t, dbPath(t))
	done := make(chan struct{})
	q := jobs.NewQueue(e.jobs, e.db, "direct", func(context.Context, jobs.Item[mail]) error { close(done); return nil }, fastQueue...)
	tegeltest.Start(t, e.app)
	if _, err := q.Enqueue(context.Background(), nil, mail{}); err != nil {
		t.Fatal(err)
	}
	<-done
}

func TestRetryCommand(t *testing.T) {
	path := dbPath(t)
	e := newQueueEnv(t, path)
	var fail atomic.Bool
	fail.Store(true)
	q := jobs.NewQueue(e.jobs, e.db, "cmd", func(context.Context, jobs.Item[mail]) error {
		if fail.Load() {
			return jobs.Permanent(errors.New("nope"))
		}
		return nil
	}, fastQueue...)
	tegeltest.Start(t, e.app)
	e.enqueue(context.Background(), q, mail{})
	eventually(t, "dead", func() bool { s, _ := q.Stats(context.Background()); return s.Dead == 1 })
	fail.Store(false)

	var out strings.Builder
	cmd := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"jobs", "retry", "cmd"}), core.WithStdout(&out)))
	cj := jobs.New(cmd)
	cd := sqlite.New(cmd, sqlite.WithPath(path))
	migrate.New(cmd, cd, migrate.MustMerge(jobs.Migrations))
	jobs.NewQueue(cj, cd, "cmd", func(context.Context, jobs.Item[mail]) error { return nil })
	if err := cmd.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "1 item") {
		t.Fatalf("output %q", out.String())
	}
	eventually(t, "retried and done", func() bool { s, _ := q.Stats(context.Background()); return s.Dead == 0 && s.Done == 1 })
	bad := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"jobs", "retry", "nope"})))
	jobs.New(bad)
	if err := bad.RunContext(context.Background()); err == nil {
		t.Fatal("unknown queue must fail")
	}
}

func TestWorkersOffStillEnqueues(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_JOBS_WORKERS=false"))
	d := sqlite.New(app, sqlite.WithPath(dbPath(t)))
	migrate.New(app, d, migrate.MustMerge(jobs.Migrations))
	var runs atomic.Int32
	q := jobs.NewQueue(jobs.New(app), d, "off", func(context.Context, jobs.Item[mail]) error { runs.Add(1); return nil }, fastQueue...)
	tegeltest.Start(t, app)
	if _, err := q.Enqueue(context.Background(), nil, mail{}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if s, _ := q.Stats(context.Background()); runs.Load() != 0 || s.Pending != 1 {
		t.Fatalf("%d runs, %+v", runs.Load(), s)
	}
}

// A running item has already read its inputs: enqueuing its key again
// adds a new item, which runs after it. If the running one then fails,
// the newer item covers it.
func TestKeyDoesNotDedupAgainstARunningItem(t *testing.T) {
	e := newQueueEnv(t, dbPath(t))
	started := make(chan string, 4)
	release := make(chan error)
	q := jobs.NewQueue(e.jobs, e.db, "reindex", func(_ context.Context, it jobs.Item[mail]) error {
		started <- it.Args.To
		return <-release
	}, append(fastQueue, jobs.Concurrency(1))...)
	tegeltest.Start(t, e.app)
	ctx := withTenant(context.Background(), "acme")
	first := e.enqueue(ctx, q, mail{To: "a"}, jobs.Key("idx"))
	if got := <-started; got != "a" {
		t.Fatalf("started %s", got)
	}
	second := e.enqueue(ctx, q, mail{To: "b"}, jobs.Key("idx"))
	if second == first {
		t.Fatal("deduplicated against the running item")
	}
	if third := e.enqueue(ctx, q, mail{To: "c"}, jobs.Key("idx")); third != second {
		t.Fatalf("pending duplicate got a new item %s, want %s", third, second)
	}
	release <- errors.New("flaky") // a retry would collide with the pending item
	if got := <-started; got != "b" {
		t.Fatalf("started %s", got)
	}
	release <- nil
	eventually(t, "settled", func() bool { s, _ := q.Stats(ctx); return s.Pending == 0 && s.Done == 2 })
}

// A worker can claim the waiting twin between Enqueue's INSERT and its
// lookup. The claimed item is running, so the key gets a new waiting item.
func TestKeyEnqueueAfterTheTwinIsClaimedAddsANewItem(t *testing.T) {
	e := newQueueEnv(t, dbPath(t))
	q := jobs.NewQueue(e.jobs, e.db, "reindex", func(context.Context, jobs.Item[mail]) error { return nil }, fastQueue...)
	tegeltest.Start(t, e.app)
	ctx := context.Background()
	first, err := q.Enqueue(ctx, nil, mail{To: "a"}, jobs.Key("idx"))
	if err != nil {
		t.Fatal(err)
	}
	jobs.SetAfterKeyConflict(q, func() {
		if _, err := e.db.ExecContext(ctx, `UPDATE tegel_job_items SET locked_by = 'another-worker' WHERE id = ?`, first); err != nil {
			t.Error(err)
		}
	})
	second, err := q.Enqueue(ctx, nil, mail{To: "b"}, jobs.Key("idx"))
	if err != nil {
		t.Fatalf("enqueue racing a claim: %v", err)
	}
	if second == first {
		t.Fatal("deduplicated against the claimed item")
	}
}
