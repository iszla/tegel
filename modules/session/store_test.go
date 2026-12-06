package session_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/session/sessiontest"
	"github.com/iszla/tegel/tegeltest"
)

func TestMemoryStore(t *testing.T) {
	sessiontest.Run(t, session.NewMemoryStore())
}

func TestSQLStoreOnSQLite(t *testing.T) {
	app := tegeltest.New(t)
	d := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/s.db"))
	migrate.New(app, d, migrate.MustMerge(session.Migrations))
	store := session.NewSQLStore(d)
	session.New(app, session.WithStore(store))
	tegeltest.Start(t, app)
	sessiontest.Run(t, store)
}

func TestSQLStoreServesSessions(t *testing.T) {
	app := tegeltest.New(t)
	d := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/s.db"))
	migrate.New(app, d, migrate.MustMerge(session.Migrations))
	store := session.NewSQLStore(d)
	session.New(app, session.WithStore(store))
	routes(app)
	e := &env{srv: tegeltest.Start(t, app)}
	tok := e.login(t)
	if res, _ := e.do(http.MethodGet, "/me", tok); res.Body != "anna" {
		t.Fatalf("me %+v", res)
	}
}

func TestSQLStoreWithoutItsTableFailsStart(t *testing.T) {
	app := tegeltest.New(t)
	session.New(app, session.WithStore(session.NewSQLStore(sqlite.New(app, sqlite.WithPath(t.TempDir()+"/s.db")))))
	err := app.Start(context.Background())
	_ = app.Stop(context.Background())
	if err == nil || !strings.Contains(err.Error(), "table tegel_sessions is missing") {
		t.Fatalf("start: %v", err)
	}
}
