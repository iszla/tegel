package live_test

import (
	"database/sql"
	"go/build"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/live"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
)

// signedIn is a small service: no authz, one tenant.
func signedIn(t *testing.T, extraEnv ...string) (*core.App, *env) {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(append([]string{"TEGEL_LIVE_POLL=10ms"}, extraEnv...)...))
	tenants := tenant.New(app)
	d := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/live.db"))
	auth.New(app, bearer{})
	migrate.New(app, d, migrate.MustMerge(live.Migrations))
	l := live.New(app, d, live.SignedIn(tenants))
	l.Topics(live.Family{Prefix: "news"}, live.Family{Prefix: "retro:", Guests: true, Check: allowAll})
	return app, &env{t: t, db: d, live: l}
}

func (e *env) start(app *core.App) {
	e.t.Helper()
	e.srv = tegeltest.Start(e.t, app)
	tr := &http.Transport{}
	e.client = &http.Client{Transport: tr}
	e.t.Cleanup(tr.CloseIdleConnections)
}

func TestSignedInLetsEveryUserListen(t *testing.T) {
	app, e := signedIn(t)
	e.start(app)
	s := e.open("", "anna", "topics=news,user:anna")
	s.ready(t)
	e.publish("default", "news", "", "x", "all")
	e.publish("default", "news", "user:bert", "x", "bert's")
	e.publish("default", "user:anna", "user:anna", "x", "hers")
	for _, want := range []string{"all", "hers"} {
		if m := s.next(t); m.Data["id"] != want {
			t.Fatalf("got %v, want %s", m.Data, want)
		}
	}
	for who, want := range map[string]int{
		"":                        http.StatusUnauthorized,
		"app-robot":               http.StatusForbidden,
		"guest-v@default/retro:7": http.StatusForbidden,
	} {
		if s := e.open("", who, "topics=news,retro:7"); s.status != want {
			t.Errorf("%q: %d, want %d", who, s.status, want)
		}
	}
}

// Nobody has permissions, so an event that needs one would reach nobody.
func TestSignedInRefusesScopesNobodyHas(t *testing.T) {
	app, e := signedIn(t)
	e.start(app)
	ctx := in("default")
	err := e.db.Tx(ctx, func(tx *sql.Tx) error {
		_, err := e.live.Publish(ctx, tx, "news", "project:a", live.Event{Type: "x"})
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "project:a") {
		t.Errorf("Publish: %v", err)
	}
}

func TestSignedInNeedsOneTenant(t *testing.T) {
	app, _ := signedIn(t, "TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS=acme,globex")
	if err := app.Err(); err == nil || !strings.Contains(err.Error(), "SignedIn") {
		t.Errorf("started with two tenants: %v", err)
	}
}

func TestGrantsRefusesApps(t *testing.T) {
	e := setup(t)
	e.must(e.az.Grant(in("acme"), "app:robot", "viewer", authz.All))
	if s := e.open("acme", "app-robot", "topics=board:1"); s.status != http.StatusForbidden {
		t.Errorf("app: %d", s.status)
	}
}

// A service without authz must not get its tables: `tegel sync` copies the
// migrations of every module that the service compiles.
func TestDoesNotCompileAuthz(t *testing.T) {
	pkg, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(pkg.Imports, "github.com/iszla/tegel/modules/authz") {
		t.Error("live imports authz")
	}
}
