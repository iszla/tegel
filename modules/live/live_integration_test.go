//go:build integration

package live_test

import (
	"testing"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestPostgres(t *testing.T) {
	e := setupOn(t, func(app *core.App) *db.DB { return postgres.New(app) }, nil, "TEGEL_DB_URL="+containers.Postgres(t))
	s := e.open("acme", "anna", "topics=board:1")
	last := s.ready(t)
	e.publish("acme", "board:1", "project:b", "x", "hidden")
	e.publish("acme", "board:1", "project:a", "x", "p1")
	if m := s.next(t); m.Data["id"] != "p1" {
		t.Fatalf("%+v", m)
	}
	r := e.open("acme", "anna", "topics=board:1", "Last-Event-ID", last)
	if m := r.next(t); m.Data["id"] != "p1" {
		t.Fatalf("replay %+v", m)
	}
	e.must(e.live.Prune(t.Context()))
}
