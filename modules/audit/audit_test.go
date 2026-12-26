package audit_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/audit"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
)

var ctx = context.Background()

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type actorKey struct{}

func setup(t *testing.T, env ...string) (*audit.Log, *clock, *tegeltest.Server) {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(append(env, "TEGEL_SERVER_TRUSTED_PROXIES=127.0.0.1")...))
	c := &clock{t: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)}
	d := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/app.db"))
	migrate.New(app, d, migrate.MustMerge(audit.Migrations))
	log := audit.New(app, d, audit.WithClock(c.now),
		audit.WithActor(func(ctx context.Context) string { s, _ := ctx.Value(actorKey{}).(string); return s }))
	app.Routes(func(r chi.Router) {
		r.Post("/login", func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), actorKey{}, "usr_admin")
			if err := log.Record(ctx, audit.Event{Action: "login.failed", Target: "usr_anna", Data: map[string]any{"reason": "password"}}); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusNoContent)
		})
	})
	return log, c, tegeltest.Start(t, app)
}

func TestRecordFromRequest(t *testing.T) {
	log, c, srv := setup(t)
	req := srv.NewRequest(http.MethodPost, "/login", nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	req.Header.Set("User-Agent", "test-agent")
	res := srv.Do(req)
	page, err := log.List(ctx, audit.Filter{})
	if err != nil || len(page.Events) != 1 {
		t.Fatalf("list %+v %v", page, err)
	}
	e := page.Events[0]
	if e.ID == "" || e.Action != "login.failed" || e.Actor != "usr_admin" || e.Target != "usr_anna" || e.IP != "203.0.113.9" ||
		e.UserAgent != "test-agent" || e.RequestID == "" || e.RequestID != res.Header.Get("X-Request-Id") || !e.Time.Equal(c.now()) || e.Data["reason"] != "password" {
		t.Fatalf("event %+v (request id header %q)", e, res.Header.Get("X-Request-Id"))
	}
}

// Request headers may carry any bytes; stored text is always valid UTF-8
// (Postgres rejects anything else), and a long user agent is cut on a rune
// boundary.
func TestRecordStoresValidUTF8(t *testing.T) {
	log, _, srv := setup(t)
	for _, ua := range []string{"evil\xff\xfe", strings.Repeat("a", 511) + "é"} {
		req := srv.NewRequest(http.MethodPost, "/login", nil)
		req.Header.Set("User-Agent", ua)
		srv.Do(req)
	}
	if err := log.Record(ctx, audit.Event{Action: "x\xff", Actor: "a\xfe", Target: "t\x00"}); err != nil {
		t.Fatal(err)
	}
	page, err := log.List(ctx, audit.Filter{})
	if err != nil || len(page.Events) != 3 {
		t.Fatalf("%+v %v", page, err)
	}
	for _, e := range page.Events {
		for _, s := range []string{e.Action, e.Actor, e.Target, e.UserAgent} {
			if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
				t.Errorf("stored %q", s)
			}
		}
	}
}

func TestRecordOutsideRequestAndValidation(t *testing.T) {
	log, _, _ := setup(t)
	if err := log.Record(ctx, audit.Event{Action: "keys.rotated", Actor: "system"}); err != nil {
		t.Fatal(err)
	}
	if err := log.Record(ctx, audit.Event{}); !errors.Is(err, audit.ErrNoAction) {
		t.Fatalf("empty action: %v", err)
	}
	page, _ := log.List(ctx, audit.Filter{})
	if len(page.Events) != 1 || page.Events[0].Actor != "system" || page.Events[0].IP != "" {
		t.Fatalf("%+v", page.Events)
	}
}

func TestFiltersAndPaging(t *testing.T) {
	log, c, _ := setup(t)
	rec := func(action, actor, target string) {
		t.Helper()
		if err := log.Record(ctx, audit.Event{Action: action, Actor: actor, Target: target}); err != nil {
			t.Fatal(err)
		}
		c.add(time.Minute)
	}
	start := c.now()
	rec("login.ok", "usr_a", "")
	rec("login.failed", "", "usr_b")
	rec("app.created", "usr_a", "app_1")
	rec("login.ok", "usr_b", "")
	mid := c.now()
	rec("loginx", "usr_a", "")

	ids := func(f audit.Filter) []string {
		t.Helper()
		p, err := log.List(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, e := range p.Events {
			out = append(out, e.Action+"/"+e.Actor+e.Target)
		}
		return out
	}
	eq := func(name string, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: %v want %v", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: %v want %v", name, got, want)
			}
		}
	}
	eq("all newest first", ids(audit.Filter{}), "loginx/usr_a", "login.ok/usr_b", "app.created/usr_aapp_1", "login.failed/usr_b", "login.ok/usr_a")
	eq("action prefix", ids(audit.Filter{Action: "login."}), "login.ok/usr_b", "login.failed/usr_b", "login.ok/usr_a")
	eq("exact action", ids(audit.Filter{Action: "login.ok"}), "login.ok/usr_b", "login.ok/usr_a")
	eq("actor", ids(audit.Filter{Actor: "usr_a"}), "loginx/usr_a", "app.created/usr_aapp_1", "login.ok/usr_a")
	eq("subject is actor or target", ids(audit.Filter{Subject: "usr_b"}), "login.ok/usr_b", "login.failed/usr_b")
	eq("time range", ids(audit.Filter{Since: start.Add(time.Minute), Until: mid}), "login.ok/usr_b", "app.created/usr_aapp_1", "login.failed/usr_b")

	p1, _ := log.List(ctx, audit.Filter{Limit: 2})
	if len(p1.Events) != 2 || p1.Next == "" {
		t.Fatalf("page 1 %+v", p1)
	}
	p2, _ := log.List(ctx, audit.Filter{Limit: 2, Before: p1.Next})
	p3, _ := log.List(ctx, audit.Filter{Limit: 2, Before: p2.Next})
	if len(p2.Events) != 2 || len(p3.Events) != 1 || p3.Next != "" || p2.Events[0].Action != "app.created" || p3.Events[0].Action != "login.ok" {
		t.Fatalf("paging %+v %+v", p2, p3)
	}
}

func TestPrune(t *testing.T) {
	log, c, _ := setup(t, "TEGEL_AUDIT_RETENTION=720h")
	_ = log.Record(ctx, audit.Event{Action: "old"})
	c.add(31 * 24 * time.Hour)
	_ = log.Record(ctx, audit.Event{Action: "new"})
	n, err := log.Prune(ctx)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d %v", n, err)
	}
	p, _ := log.List(ctx, audit.Filter{})
	if len(p.Events) != 1 || p.Events[0].Action != "new" {
		t.Fatalf("%+v", p.Events)
	}
}

func TestKeepForever(t *testing.T) {
	log, c, _ := setup(t, "TEGEL_AUDIT_RETENTION=0s")
	_ = log.Record(ctx, audit.Event{Action: "old"})
	c.add(10 * 365 * 24 * time.Hour)
	if n, err := log.Prune(ctx); err != nil || n != 0 {
		t.Fatalf("pruned %d %v", n, err)
	}
}

func TestTenantFromContext(t *testing.T) {
	log, c, _ := setup(t)
	rec := func(ctx context.Context, e audit.Event) {
		t.Helper()
		if err := log.Record(ctx, e); err != nil {
			t.Fatal(err)
		}
		c.add(time.Millisecond)
	}
	rec(tenant.With(ctx, "acme"), audit.Event{Action: "grant.added"})
	rec(tenant.With(ctx, "globex"), audit.Event{Action: "grant.added"})
	rec(ctx, audit.Event{Action: "keys.rotated", Actor: "system"})
	rec(tenant.With(ctx, "acme"), audit.Event{Action: "explicit", Tenant: "initech"})
	tenants := func(f audit.Filter) []string {
		t.Helper()
		p, err := log.List(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, e := range p.Events {
			out = append(out, e.Action+"@"+e.Tenant)
		}
		return out
	}
	if got := fmt.Sprint(tenants(audit.Filter{})); got != "[explicit@initech keys.rotated@ grant.added@globex grant.added@acme]" {
		t.Fatalf("all: %s", got)
	}
	if got := fmt.Sprint(tenants(audit.Filter{Tenant: "acme"})); got != "[grant.added@acme]" {
		t.Fatalf("acme: %s", got)
	}
	// Inside a tenant, List sees only that tenant unless asked for all.
	p, err := log.List(tenant.With(ctx, "globex"), audit.Filter{})
	if err != nil || len(p.Events) != 1 || p.Events[0].Tenant != "globex" {
		t.Fatalf("in globex: %+v %v", p.Events, err)
	}
	if p, _ := log.List(tenant.With(ctx, "globex"), audit.Filter{AllTenants: true}); len(p.Events) != 4 {
		t.Fatalf("all tenants from globex: %d", len(p.Events))
	}
}

// The module never creates or alters tables: a table from before
// tenant_id (tegel ≤ v0.3) fails start and says what to do.
func TestOutdatedTableFailsStart(t *testing.T) {
	path := t.TempDir() + "/app.db"
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE tegel_audit (id TEXT PRIMARY KEY, time_ms BIGINT NOT NULL, action TEXT NOT NULL, actor TEXT NOT NULL,
target TEXT NOT NULL, ip TEXT NOT NULL, user_agent TEXT NOT NULL, request_id TEXT NOT NULL, data TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()

	app := tegeltest.New(t)
	audit.New(app, sqlite.New(app, sqlite.WithPath(path)))
	err = app.Start(ctx)
	if err == nil || !strings.Contains(err.Error(), "tegel_audit lacks columns tenant_id") {
		t.Fatalf("start: %v", err)
	}
	_ = app.Stop(ctx)
}

// The migration adopts a table that is already current.
func TestMigrationAdoptsAnExistingTable(t *testing.T) {
	path := t.TempDir() + "/app.db"
	app := tegeltest.New(t)
	d := sqlite.New(app, sqlite.WithPath(path))
	tegeltest.Start(t, app)
	b, err := audit.Migrations.ReadFile("migrations/V1__audit_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.ExecContext(ctx, string(b)); err != nil {
		t.Fatal(err)
	}
	_ = app.Stop(ctx)

	app = tegeltest.New(t)
	d = sqlite.New(app, sqlite.WithPath(path))
	migrate.New(app, d, migrate.MustMerge(audit.Migrations))
	audit.New(app, d)
	tegeltest.Start(t, app)
}

// An App may be started again after Stop; each run gets its own prune loop.
func TestRestartAfterStop(t *testing.T) {
	app := tegeltest.New(t)
	d := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/app.db"))
	migrate.New(app, d, migrate.MustMerge(audit.Migrations))
	audit.New(app, d)
	for i := range 2 {
		if err := app.Start(ctx); err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
		if err := app.Stop(ctx); err != nil {
			t.Fatalf("stop %d: %v", i, err)
		}
	}
}

// Several events often fall in one millisecond, such as a new member and
// their role.
func TestEventsOfTheSameMomentKeepTheirOrder(t *testing.T) {
	log, _, _ := setup(t)
	keepsOrder(t, log)
}

// keepsOrder needs a log whose clock stands still.
func keepsOrder(t *testing.T, log *audit.Log) {
	t.Helper()
	const n = 30
	for i := range n {
		if err := log.Record(ctx, audit.Event{Action: fmt.Sprintf("a%02d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for before, more := "", true; more; {
		p, err := log.List(ctx, audit.Filter{Before: before, Limit: 7})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range p.Events {
			got = append(got, e.Action)
		}
		before, more = p.Next, p.Next != ""
	}
	if len(got) != n {
		t.Fatalf("%d events: %v", len(got), got)
	}
	for i, action := range got {
		if want := fmt.Sprintf("a%02d", n-1-i); action != want {
			t.Fatalf("event %d is %s, want %s: %v", i, action, want, got)
		}
	}
}
