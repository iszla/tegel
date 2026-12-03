package session_test

import (
	"net/http"
	"testing"

	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/session/sessiontest"
	"github.com/iszla/tegel/tegeltest"
)

func TestMemoryStore(t *testing.T) {
	sessiontest.Run(t, session.NewMemoryStore())
}

func TestSQLStoreOnSQLite(t *testing.T) {
	app := tegeltest.New(t)
	store := session.NewSQLStore(sqlite.New(app, sqlite.WithPath(t.TempDir()+"/s.db")))
	session.New(app, session.WithStore(store))
	tegeltest.Start(t, app)
	sessiontest.Run(t, store)
}

func TestSQLStoreServesSessions(t *testing.T) {
	app := tegeltest.New(t)
	store := session.NewSQLStore(sqlite.New(app, sqlite.WithPath(t.TempDir()+"/s.db")), session.WithTable("web_sessions"))
	session.New(app, session.WithStore(store))
	routes(app)
	e := &env{srv: tegeltest.Start(t, app)}
	tok := e.login(t)
	if res, _ := e.do(http.MethodGet, "/me", tok); res.Body != "anna" {
		t.Fatalf("me %+v", res)
	}
}
