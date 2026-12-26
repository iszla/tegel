package webhooks_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/modules/webhooks"
	"github.com/iszla/tegel/tegeltest"
)

// received is one request the receiver got.
type received struct {
	header http.Header
	body   []byte
}

type receiver struct {
	*httptest.Server
	mu   sync.Mutex
	got  []received
	fail atomic.Int32 // fail this many more requests with 500
	down atomic.Bool  // fail every request
}

func newReceiver(t testing.TB) *receiver {
	r := &receiver{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.got = append(r.got, received{header: req.Header.Clone(), body: b})
		r.mu.Unlock()
		if r.down.Load() || r.fail.Add(-1) >= 0 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("receiver on fire"))
			return
		}
		_, _ = w.Write([]byte("thanks"))
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) requests() []received {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.got)
}

type env struct {
	t     testing.TB
	app   *core.App
	db    *db.DB
	az    *authz.Authz
	hooks *webhooks.Webhooks
	recv  *receiver
	now   atomic.Int64 // unix ms; 0: real time
	// built records the owners the builder ran for.
	mu    sync.Mutex
	built []string
}

func in(id string) context.Context { return tenant.With(context.Background(), id) }

func eventually(t testing.TB, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func testKey(t testing.TB) string {
	k, err := keyring.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return "TEGEL_KEYRING_KEYS=k1=" + k
}

// envFor is the env of a test app: a keyring key, and the receiver on
// 127.0.0.1 allowed past the SSRF guard.
func envFor(t testing.TB) []string {
	return []string{testKey(t), "TEGEL_HTTPCLIENT_WEBHOOKS_ALLOW_PRIVATE=127.0.0.1/32", "TEGEL_WEBHOOKS_ALLOW_HTTP=true"}
}

func setup(t testing.TB, extraEnv ...string) *env {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(append(envFor(t), extraEnv...)...))
	return setupWith(t, app, sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "hooks.db"))))
}

func setupWith(t testing.TB, app *core.App, d *db.DB) *env {
	t.Helper()
	e := &env{t: t, app: app, db: d, recv: newReceiver(t)}
	migrate.New(app, d, migrate.MustMerge(authz.Migrations, jobs.Migrations, webhooks.Migrations))
	e.az = authz.New(app, d)
	keys := keyring.New(app)
	j := jobs.New(app)
	e.hooks = webhooks.New(app, d, j, keys, webhooks.AuthzAccess(e.az, "task.view"),
		webhooks.WithQueueOptions(jobs.PollInterval(5*time.Millisecond), jobs.Backoff(time.Millisecond, 5*time.Millisecond)))
	webhooks.SetClock(e.hooks, func() time.Time {
		if ms := e.now.Load(); ms != 0 {
			return time.UnixMilli(ms)
		}
		return time.Now()
	})
	tegeltest.Start(t, app)
	for _, ctx := range []context.Context{in("acme"), in("globex"), tenanttest.A(context.Background()), tenanttest.B(context.Background())} {
		e.must(e.az.PutRole(ctx, authz.Role{ID: "viewer", Name: "Viewer", Permissions: []string{"task.view"}}))
		for _, u := range []string{"anna", "bert"} {
			e.must(e.az.AddMember(ctx, u))
		}
		e.must(e.az.Grant(ctx, "user:anna", "viewer", "project:be"))
	}
	return e
}

func (e *env) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) subscribe(ctx context.Context, owner string, events ...string) (webhooks.Subscription, string) {
	e.t.Helper()
	s, secret, err := e.hooks.Subscribe(ctx, webhooks.NewSubscription{URL: e.recv.URL + "/hook", Owner: owner, Events: events})
	e.must(err)
	return s, secret
}

// build gives each owner a payload naming them.
func (e *env) build(_ context.Context, owner string) (any, error) {
	e.mu.Lock()
	e.built = append(e.built, owner)
	e.mu.Unlock()
	return map[string]string{"task": "T-1", "for": owner}, nil
}

func (e *env) emit(ctx context.Context, ev webhooks.Event) {
	e.t.Helper()
	if ev.Scope == "" {
		ev.Scope = "project:be"
	}
	e.must(e.db.Tx(ctx, func(tx *sql.Tx) error { return e.hooks.Emit(ctx, tx, ev, e.build) }))
}

func (e *env) attempts(ctx context.Context, f webhooks.AttemptFilter) []webhooks.Attempt {
	e.t.Helper()
	a, err := e.hooks.Attempts(ctx, f)
	e.must(err)
	return a
}

type envelope struct {
	ID        string            `json:"id"`
	Type      string            `json:"type"`
	Timestamp time.Time         `json:"timestamp"`
	Sequence  int64             `json:"sequence"`
	Data      map[string]string `json:"data"`
}

// Emit checks access inside the caller's transaction. Through the pool,
// each caller would hold one connection and wait for a second, so more
// concurrent callers than connections would stall until their deadline.
func TestEmitNeedsNoSecondConnection(t *testing.T) {
	const pool, callers = 2, 8
	app := tegeltest.New(t, tegeltest.WithEnv(append(envFor(t), fmt.Sprintf("TEGEL_DB_POOL_MAX_OPEN_CONNS=%d", pool))...))
	e := setupWith(t, app, sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "hooks.db"))))
	e.subscribe(in("acme"), "user:anna", "task.*")
	ctx, cancel := context.WithTimeout(in("acme"), 3*time.Second)
	defer cancel()
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			errs <- e.db.Tx(ctx, func(tx *sql.Tx) error {
				return e.hooks.Emit(ctx, tx, webhooks.Event{Name: "task.updated", Scope: "project:be"}, e.build)
			})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "every delivery", func() bool { return len(e.recv.requests()) == callers })
}

func TestEmitSendsSignedPayloadsToWhoMaySee(t *testing.T) {
	e := setup(t)
	ctx := in("acme")
	anna, annaSecret := e.subscribe(ctx, "user:anna", "task.*")
	e.subscribe(ctx, "user:bert", "*")                    // no access to project:be
	e.subscribe(ctx, "user:anna", "comment.created")      // other event
	e.subscribe(in("globex"), "user:anna", "task.update") // other tenant
	e.emit(ctx, webhooks.Event{Name: "task.updated", Sequence: 42})

	eventually(t, "a delivery", func() bool { return len(e.attempts(ctx, webhooks.AttemptFilter{})) == 1 })
	got := e.recv.requests()
	if len(got) != 1 {
		t.Fatalf("%d requests", len(got))
	}
	if e.built[0] != "user:anna" || len(e.built) != 1 {
		t.Fatalf("built for %v", e.built)
	}
	r := got[0]
	if err := webhooks.Verify(annaSecret, r.header, r.body, time.Minute); err != nil {
		t.Fatalf("signature: %v", err)
	}
	if err := webhooks.Verify(annaSecret, r.header, append(r.body, ' '), time.Minute); err == nil {
		t.Fatal("tampered body verified")
	}
	var env envelope
	e.must(json.Unmarshal(r.body, &env))
	if env.ID == "" || env.ID != r.header.Get("Webhook-Id") || env.Type != "task.updated" || env.Sequence != 42 ||
		env.Data["for"] != "user:anna" || env.Timestamp.IsZero() || r.header.Get("Content-Type") != "application/json" {
		t.Fatalf("payload %s headers %v", r.body, r.header)
	}
	a := e.attempts(ctx, webhooks.AttemptFilter{Subscription: anna.ID})[0]
	if a.Status != webhooks.Succeeded || a.Attempt != 1 || a.ResponseCode != 200 || a.Response != "thanks" ||
		a.DeliveryID != env.ID || a.Event != "task.updated" || a.At.IsZero() {
		t.Fatalf("attempt %+v", a)
	}
	s, err := e.hooks.Get(ctx, anna.ID)
	e.must(err)
	if s.LastSuccess.IsZero() || !s.FailingSince.IsZero() || !s.Enabled {
		t.Fatalf("subscription %+v", s)
	}
	d, err := e.hooks.Delivery(ctx, env.ID)
	e.must(err)
	if d.Event != "task.updated" || d.SubscriptionID != anna.ID || !strings.Contains(string(d.Payload), `"for":"user:anna"`) {
		t.Fatalf("delivery %+v", d)
	}
}

func TestBuilderCanSkipAnOwner(t *testing.T) {
	e := setup(t)
	ctx := in("acme")
	e.subscribe(ctx, "user:anna", "*")
	e.must(e.db.Tx(ctx, func(tx *sql.Tx) error {
		return e.hooks.Emit(ctx, tx, webhooks.Event{Name: "task.created", Scope: "project:be"}, func(context.Context, string) (any, error) {
			return nil, nil
		})
	}))
	time.Sleep(30 * time.Millisecond)
	if n := len(e.recv.requests()); n != 0 {
		t.Fatalf("%d requests", n)
	}
}

func TestEmitRefusesIncompleteEvents(t *testing.T) {
	e := setup(t)
	ctx := in("acme")
	for name, ev := range map[string]webhooks.Event{"no name": {Scope: "project:be"}, "no scope": {Name: "task.created"}} {
		if err := e.db.Tx(ctx, func(tx *sql.Tx) error { return e.hooks.Emit(ctx, tx, ev, e.build) }); !errors.Is(err, webhooks.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := e.db.Tx(ctx, func(tx *sql.Tx) error {
		return e.hooks.Emit(ctx, tx, webhooks.Event{Name: "x", Scope: "y"}, nil)
	}); !errors.Is(err, webhooks.ErrInvalid) {
		t.Errorf("no builder: %v", err)
	}
}

func TestRolledBackEmitSendsNothing(t *testing.T) {
	e := setup(t)
	ctx := in("acme")
	e.subscribe(ctx, "user:anna", "*")
	boom := errors.New("boom")
	err := e.db.Tx(ctx, func(tx *sql.Tx) error {
		if err := e.hooks.Emit(ctx, tx, webhooks.Event{Name: "task.created", Scope: "project:be"}, e.build); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if n := len(e.recv.requests()); n != 0 {
		t.Fatalf("%d requests", n)
	}
}

func TestRetriesUntilSuccessAndLogsEveryAttempt(t *testing.T) {
	e := setup(t)
	ctx := in("acme")
	s, _ := e.subscribe(ctx, "user:anna", "*")
	e.recv.fail.Store(2)
	e.emit(ctx, webhooks.Event{Name: "task.created"})
	eventually(t, "success", func() bool {
		a := e.attempts(ctx, webhooks.AttemptFilter{Subscription: s.ID})
		return len(a) == 3 && a[0].Status == webhooks.Succeeded
	})
	a := e.attempts(ctx, webhooks.AttemptFilter{Subscription: s.ID})
	// Newest first.
	if a[0].Attempt != 3 || a[1].Attempt != 2 || a[1].Status != webhooks.Failed || a[1].ResponseCode != 500 || a[1].Response != "receiver on fire" {
		t.Fatalf("attempts %+v", a)
	}
	ids := map[string]bool{}
	for _, r := range e.recv.requests() {
		ids[r.header.Get("Webhook-Id")] = true
	}
	if len(ids) != 1 {
		t.Fatalf("retries changed the id: %v", ids)
	}
	if got, _ := e.hooks.Get(ctx, s.ID); !got.FailingSince.IsZero() {
		t.Fatalf("still failing after success: %+v", got)
	}
	if page := e.attempts(ctx, webhooks.AttemptFilter{Delivery: a[0].DeliveryID, Limit: 2}); len(page) != 2 {
		t.Fatalf("limit: %d", len(page))
	}
}

func TestAccessIsCheckedAgainOnEveryAttempt(t *testing.T) {
	e := setup(t)
	ctx := in("acme")
	s, _ := e.subscribe(ctx, "user:anna", "*")
	e.recv.down.Store(true)
	e.emit(ctx, webhooks.Event{Name: "task.created"})
	eventually(t, "a failed attempt", func() bool { return len(e.attempts(ctx, webhooks.AttemptFilter{})) >= 1 })
	e.must(e.az.Revoke(ctx, "user:anna", "viewer", "project:be"))
	eventually(t, "dropped", func() bool {
		a := e.attempts(ctx, webhooks.AttemptFilter{})
		return len(a) > 0 && a[0].Status == webhooks.Dropped
	})
	n := len(e.recv.requests())
	time.Sleep(30 * time.Millisecond)
	if len(e.recv.requests()) != n {
		t.Fatal("kept sending after access was lost")
	}
	a := e.attempts(ctx, webhooks.AttemptFilter{Subscription: s.ID})
	if !strings.Contains(a[0].Error, "access") {
		t.Fatalf("dropped attempt %+v", a[0])
	}
}

func TestRedeliverSendsTheSameDeliveryAgain(t *testing.T) {
	e := setup(t)
	ctx := in("acme")
	e.subscribe(ctx, "user:anna", "*")
	e.emit(ctx, webhooks.Event{Name: "task.created"})
	eventually(t, "delivered", func() bool { return len(e.recv.requests()) == 1 })
	first := e.recv.requests()[0]
	id := first.header.Get("Webhook-Id")
	// The receiver sees a request before its attempt is logged, and attempts
	// are numbered by what is logged.
	eventually(t, "first attempt logged", func() bool { return len(e.attempts(ctx, webhooks.AttemptFilter{Delivery: id})) == 1 })
	e.must(e.hooks.Redeliver(ctx, id))
	eventually(t, "redelivered", func() bool { return len(e.recv.requests()) == 2 })
	again := e.recv.requests()[1]
	if again.header.Get("Webhook-Id") != id || string(again.body) != string(first.body) {
		t.Fatalf("redelivery differs: %v %s", again.header, again.body)
	}
	eventually(t, "logged", func() bool {
		a := e.attempts(ctx, webhooks.AttemptFilter{Delivery: id})
		return len(a) == 2 && a[0].Attempt == 2
	})

	if err := e.hooks.Redeliver(ctx, "nope"); !errors.Is(err, webhooks.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if err := e.hooks.Redeliver(in("globex"), id); !errors.Is(err, webhooks.ErrNotFound) {
		t.Fatalf("other tenant: %v", err)
	}
	// A redelivery after access was lost is dropped too.
	e.must(e.az.Revoke(ctx, "user:anna", "viewer", "project:be"))
	e.must(e.hooks.Redeliver(ctx, id))
	eventually(t, "dropped", func() bool {
		a := e.attempts(ctx, webhooks.AttemptFilter{Delivery: id})
		return len(a) == 3 && a[0].Status == webhooks.Dropped
	})
	if len(e.recv.requests()) != 2 {
		t.Fatal("sent after access was lost")
	}
}

func TestDisabledAfterFiveDaysOfFailures(t *testing.T) {
	e := setup(t)
	ctx := in("acme")
	start := time.Now()
	e.now.Store(start.UnixMilli())
	var disabled []webhooks.Subscription
	var mu sync.Mutex
	e.hooks.OnDisabled(func(ctx context.Context, s webhooks.Subscription) {
		if tenant.From(ctx) != "acme" {
			t.Errorf("tenant %q", tenant.From(ctx))
		}
		mu.Lock()
		disabled = append(disabled, s)
		mu.Unlock()
	})
	s, _ := e.subscribe(ctx, "user:anna", "*")
	e.recv.down.Store(true)
	e.emit(ctx, webhooks.Event{Name: "task.created"})
	eventually(t, "failing", func() bool { got, _ := e.hooks.Get(ctx, s.ID); return !got.FailingSince.IsZero() })
	if got, _ := e.hooks.Get(ctx, s.ID); !got.Enabled || !got.FailingSince.Equal(time.UnixMilli(start.UnixMilli()).UTC()) {
		t.Fatalf("after first failures %+v", got)
	}
	e.failUntil(ctx, s.ID, start.Add(5*24*time.Hour+time.Minute))
	time.Sleep(30 * time.Millisecond)
	n := len(e.recv.requests())
	time.Sleep(30 * time.Millisecond)
	if len(e.recv.requests()) != n {
		t.Fatal("still sending to a disabled subscription")
	}
	mu.Lock()
	if len(disabled) != 1 || disabled[0].ID != s.ID || disabled[0].DisabledReason != webhooks.ReasonFailing {
		t.Fatalf("disabled events %+v", disabled)
	}
	mu.Unlock()
	// New events skip it; enabling starts over.
	e.emit(ctx, webhooks.Event{Name: "task.created"})
	time.Sleep(30 * time.Millisecond)
	if len(e.recv.requests()) != n {
		t.Fatal("emitted to a disabled subscription")
	}
	e.recv.down.Store(false)
	e.must(e.hooks.Enable(ctx, s.ID))
	got, _ := e.hooks.Get(ctx, s.ID)
	if !got.Enabled || got.DisabledReason != "" || !got.FailingSince.IsZero() {
		t.Fatalf("enabled %+v", got)
	}
}

// failUntil moves the clock to until in steps of 12 h, shorter than
// retry_for, waiting at each for another failed attempt, as a receiver
// that stays down sees, until the subscription is disabled.
func (e *env) failUntil(ctx context.Context, sub string, until time.Time) {
	e.t.Helper()
	enabled := func() bool { got, _ := e.hooks.Get(ctx, sub); return got.Enabled }
	for at := time.UnixMilli(e.now.Load()); at.Before(until) && enabled(); {
		if at = at.Add(12 * time.Hour); at.After(until) {
			at = until
		}
		n := len(e.attempts(ctx, webhooks.AttemptFilter{Subscription: sub, Limit: 200}))
		e.now.Store(at.UnixMilli())
		// An attempt is logged before it disables the subscription, so the
		// loop may get here just before that: then no more attempts come.
		eventually(e.t, "another attempt", func() bool {
			return len(e.attempts(ctx, webhooks.AttemptFilter{Subscription: sub, Limit: 200})) > n || !enabled()
		})
	}
	eventually(e.t, "disabled", func() bool { return !enabled() })
}

// A failure long after the previous attempt is no evidence that the
// receiver was down in between: it starts a new failing spell instead of
// disabling the subscription on its own.
func TestQuietGapStartsANewFailingSpell(t *testing.T) {
	// A short retry_for, so the first delivery is given up quickly.
	e := setup(t, "TEGEL_WEBHOOKS_RETRY_FOR=300ms")
	ctx := in("acme")
	start := time.Now()
	e.now.Store(start.UnixMilli())
	s, _ := e.subscribe(ctx, "user:anna", "*")
	e.recv.down.Store(true)
	e.emit(ctx, webhooks.Event{Name: "task.created"})
	eventually(t, "failing", func() bool { got, _ := e.hooks.Get(ctx, s.ID); return !got.FailingSince.IsZero() })
	time.Sleep(400 * time.Millisecond) // the delivery is given up
	later := start.Add(6 * 24 * time.Hour)
	e.now.Store(later.UnixMilli())
	n := len(e.attempts(ctx, webhooks.AttemptFilter{Subscription: s.ID, Limit: 200}))
	e.emit(ctx, webhooks.Event{Name: "task.created"})
	eventually(t, "the new delivery failing", func() bool {
		return len(e.attempts(ctx, webhooks.AttemptFilter{Subscription: s.ID, Limit: 200})) > n
	})
	// An attempt is logged before it updates the subscription.
	var got webhooks.Subscription
	deadline := time.Now().Add(5 * time.Second)
	for got.FailingSince.Before(start.Add(24*time.Hour)) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		var err error
		got, err = e.hooks.Get(ctx, s.ID)
		e.must(err)
		if !got.Enabled {
			break
		}
	}
	if !got.Enabled || !got.FailingSince.Equal(time.UnixMilli(later.UnixMilli()).UTC()) {
		t.Fatalf("after one failure following a quiet gap: enabled %v, failing since %v, want %v", got.Enabled, got.FailingSince, later.UTC())
	}
}

// The failure that disables a subscription doesn't lose its delivery: it
// is sent once the subscription is enabled again, within retry_for.
func TestDeliveryThatDisablesIsSentAfterEnable(t *testing.T) {
	e := setup(t)
	ctx := in("acme")
	start := time.Now()
	e.now.Store(start.UnixMilli())
	s, _ := e.subscribe(ctx, "user:anna", "*")
	e.recv.down.Store(true)
	e.emit(ctx, webhooks.Event{Name: "task.created"})
	eventually(t, "failing", func() bool { got, _ := e.hooks.Get(ctx, s.ID); return !got.FailingSince.IsZero() })
	e.failUntil(ctx, s.ID, start.Add(5*24*time.Hour+time.Minute))
	e.recv.down.Store(false)
	e.must(e.hooks.Enable(ctx, s.ID))
	eventually(t, "delivered after enable", func() bool {
		a := e.attempts(ctx, webhooks.AttemptFilter{Subscription: s.ID, Limit: 1})
		return len(a) == 1 && a[0].Status == webhooks.Succeeded
	})
	for _, a := range e.attempts(ctx, webhooks.AttemptFilter{Subscription: s.ID, Limit: 200}) {
		if a.Status == webhooks.Dropped {
			t.Fatalf("held delivery logged as dropped: %+v", a)
		}
	}
}

func TestManageSubscriptions(t *testing.T) {
	e := setup(t)
	ctx := in("acme")
	for name, n := range map[string]webhooks.NewSubscription{
		"no url":       {Owner: "user:anna", Events: []string{"*"}},
		"bad scheme":   {URL: "ftp://example.com", Owner: "user:anna", Events: []string{"*"}},
		"no host":      {URL: "https://", Owner: "user:anna", Events: []string{"*"}},
		"no events":    {URL: "https://example.com", Owner: "user:anna"},
		"mid wildcard": {URL: "https://example.com", Owner: "user:anna", Events: []string{"task.*.x"}},
		"no owner":     {URL: "https://example.com", Events: []string{"*"}},
		"bare owner":   {URL: "https://example.com", Owner: "anna", Events: []string{"*"}},
	} {
		if _, _, err := e.hooks.Subscribe(ctx, n); !errors.Is(err, webhooks.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	s, secret := e.subscribe(ctx, "app:ci", "task.*", "comment.created")
	if !strings.HasPrefix(secret, "whsec_") || s.Owner != "app:ci" || !s.Enabled || s.Created.IsZero() {
		t.Fatalf("%+v %q", s, secret)
	}
	updated, err := e.hooks.Update(ctx, s.ID, "https://example.com/new", []string{"task.created"})
	e.must(err)
	if updated.URL != "https://example.com/new" || !slices.Equal(updated.Events, []string{"task.created"}) {
		t.Fatalf("updated %+v", updated)
	}
	if _, err := e.hooks.Update(ctx, s.ID, "nope", []string{"x"}); !errors.Is(err, webhooks.ErrInvalid) {
		t.Fatalf("invalid update: %v", err)
	}
	rotated, err := e.hooks.RotateSecret(ctx, s.ID)
	e.must(err)
	if rotated == secret || !strings.HasPrefix(rotated, "whsec_") {
		t.Fatal("secret not rotated")
	}
	e.must(e.hooks.Disable(ctx, s.ID))
	if got, _ := e.hooks.Get(ctx, s.ID); got.Enabled || got.DisabledReason != webhooks.ReasonManual {
		t.Fatalf("disabled %+v", got)
	}
	e.subscribe(ctx, "user:anna", "*")
	all, err := e.hooks.Subscriptions(ctx, "")
	e.must(err)
	mine, err := e.hooks.Subscriptions(ctx, "user:anna")
	e.must(err)
	if len(all) != 2 || len(mine) != 1 || mine[0].Owner != "user:anna" {
		t.Fatalf("all %+v mine %+v", all, mine)
	}
	e.must(e.hooks.Delete(ctx, s.ID))
	for name, err := range map[string]error{
		"get":     func() error { _, err := e.hooks.Get(ctx, s.ID); return err }(),
		"delete":  e.hooks.Delete(ctx, s.ID),
		"enable":  e.hooks.Enable(ctx, s.ID),
		"disable": e.hooks.Disable(ctx, s.ID),
		"rotate":  func() error { _, err := e.hooks.RotateSecret(ctx, s.ID); return err }(),
		"update":  func() error { _, err := e.hooks.Update(ctx, s.ID, "https://x.example", []string{"*"}); return err }(),
	} {
		if !errors.Is(err, webhooks.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRotatedSecretSignsNewAttempts(t *testing.T) {
	e := setup(t)
	ctx := in("acme")
	s, old := e.subscribe(ctx, "user:anna", "*")
	secret, err := e.hooks.RotateSecret(ctx, s.ID)
	e.must(err)
	e.emit(ctx, webhooks.Event{Name: "task.created"})
	eventually(t, "delivered", func() bool { return len(e.recv.requests()) == 1 })
	r := e.recv.requests()[0]
	if webhooks.Verify(secret, r.header, r.body, time.Minute) != nil || webhooks.Verify(old, r.header, r.body, time.Minute) == nil {
		t.Fatal("not signed with the new secret only")
	}
}

func TestHTTPNeedsConfig(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv(testKey(t)))
	d := sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "hooks.db")))
	migrate.New(app, d, migrate.MustMerge(jobs.Migrations, webhooks.Migrations))
	hooks := webhooks.New(app, d, jobs.New(app), keyring.New(app), func(context.Context, authz.Querier, string, string) (bool, error) { return true, nil })
	tegeltest.Start(t, app)
	if _, _, err := hooks.Subscribe(in("acme"), webhooks.NewSubscription{URL: "http://example.com", Owner: "user:anna", Events: []string{"*"}}); !errors.Is(err, webhooks.ErrInvalid) {
		t.Fatalf("http allowed by default: %v", err)
	}
}

func TestPrivateAddressesAreBlocked(t *testing.T) {
	recv := newReceiver(t)
	app := tegeltest.New(t, tegeltest.WithEnv(testKey(t), "TEGEL_WEBHOOKS_ALLOW_HTTP=true"))
	d := sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "hooks.db")))
	migrate.New(app, d, migrate.MustMerge(jobs.Migrations, webhooks.Migrations))
	hooks := webhooks.New(app, d, jobs.New(app), keyring.New(app), func(context.Context, authz.Querier, string, string) (bool, error) { return true, nil },
		webhooks.WithQueueOptions(jobs.PollInterval(5*time.Millisecond), jobs.Backoff(time.Millisecond, 5*time.Millisecond)))
	tegeltest.Start(t, app)
	ctx := in("acme")
	_, _, err := hooks.Subscribe(ctx, webhooks.NewSubscription{URL: recv.URL, Owner: "user:anna", Events: []string{"*"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Tx(ctx, func(tx *sql.Tx) error {
		return hooks.Emit(ctx, tx, webhooks.Event{Name: "x", Scope: "s"}, func(context.Context, string) (any, error) { return 1, nil })
	}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "blocked attempt", func() bool {
		a, _ := hooks.Attempts(ctx, webhooks.AttemptFilter{})
		return len(a) > 0 && a[0].Status == webhooks.Failed && strings.Contains(a[0].Error, "not allowed")
	})
	if len(recv.requests()) != 0 {
		t.Fatal("reached a private address")
	}
	// The log doesn't reveal what the host resolved to, and a destination
	// that can never be reached isn't retried.
	time.Sleep(50 * time.Millisecond)
	a, err := hooks.Attempts(ctx, webhooks.AttemptFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 1 {
		t.Fatalf("%d attempts at a blocked address", len(a))
	}
	if a[0].Error != "destination address not allowed" {
		t.Fatalf("attempt error %q", a[0].Error)
	}
}

func TestVerify(t *testing.T) {
	secret := "whsec_" + "MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"
	body := []byte(`{"type":"x"}`)
	now := time.Now()
	sig, err := webhooks.Sign(secret, "msg_1", now, body)
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	h.Set("Webhook-Id", "msg_1")
	h.Set("Webhook-Timestamp", strconv.FormatInt(now.Unix(), 10))
	h.Set("Webhook-Signature", "v1,bogus "+sig)
	if err := webhooks.Verify(secret, h, body, time.Minute); err != nil {
		t.Fatalf("any listed signature may match: %v", err)
	}
	old := h.Clone()
	old.Set("Webhook-Timestamp", "1")
	if err := webhooks.Verify(secret, old, body, time.Minute); err == nil {
		t.Fatal("stale timestamp verified")
	}
	if _, err := webhooks.Sign("whsec_!!", "msg_1", now, body); err == nil {
		t.Fatal("bad secret signed")
	}
}

func TestPruneDeletesOldDeliveriesAndAttempts(t *testing.T) {
	e := setup(t)
	ctx := in("acme")
	e.subscribe(ctx, "user:anna", "*")
	e.emit(ctx, webhooks.Event{Name: "task.created"})
	eventually(t, "delivered", func() bool { return len(e.attempts(ctx, webhooks.AttemptFilter{})) == 1 })
	if n, err := e.hooks.Prune(ctx); err != nil || n != 0 {
		t.Fatalf("fresh: %d %v", n, err)
	}
	e.now.Store(time.Now().Add(31 * 24 * time.Hour).UnixMilli())
	if n, err := e.hooks.Prune(ctx); err != nil || n != 2 {
		t.Fatalf("pruned %d %v", n, err)
	}
	if a := e.attempts(ctx, webhooks.AttemptFilter{}); len(a) != 0 {
		t.Fatalf("left %+v", a)
	}
}

func TestTenantIsolation(t *testing.T) {
	e := setup(t)
	tenanttest.Schema(t, e.db, "tegel_webhook_subscriptions", "tegel_webhook_deliveries", "tegel_webhook_attempts")
	var subID, deliveryID string
	tenanttest.Isolation(t, func(ctx context.Context) error {
		s, _, err := e.hooks.Subscribe(ctx, webhooks.NewSubscription{URL: e.recv.URL, Owner: "user:anna", Events: []string{"*"}})
		if err != nil {
			return err
		}
		subID = s.ID
		if err := e.db.Tx(ctx, func(tx *sql.Tx) error {
			return e.hooks.Emit(ctx, tx, webhooks.Event{Name: "task.created", Scope: "project:be"}, e.build)
		}); err != nil {
			return err
		}
		eventually(t, "delivered", func() bool { a, _ := e.hooks.Attempts(ctx, webhooks.AttemptFilter{}); return len(a) == 1 })
		a, err := e.hooks.Attempts(ctx, webhooks.AttemptFilter{})
		deliveryID = a[0].DeliveryID
		return err
	}, map[string]tenanttest.Probe{
		"subscriptions": func(ctx context.Context) (bool, error) {
			s, err := e.hooks.Subscriptions(ctx, "")
			return len(s) > 0, err
		},
		"get": func(ctx context.Context) (bool, error) {
			_, err := e.hooks.Get(ctx, subID)
			if errors.Is(err, webhooks.ErrNotFound) {
				return false, nil
			}
			return err == nil, err
		},
		"attempts": func(ctx context.Context) (bool, error) {
			a, err := e.hooks.Attempts(ctx, webhooks.AttemptFilter{Subscription: subID})
			return len(a) > 0, err
		},
		"delivery": func(ctx context.Context) (bool, error) {
			_, err := e.hooks.Delivery(ctx, deliveryID)
			if errors.Is(err, webhooks.ErrNotFound) {
				return false, nil
			}
			return err == nil, err
		},
	})
}
