//go:build integration

package audit_test

import (
	"testing"

	"github.com/iszla/tegel/modules/audit"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	d := postgres.New(app)
	migrate.New(app, d, migrate.MustMerge(audit.Migrations))
	log := audit.New(app, d)
	tegeltest.Start(t, app)
	for _, a := range []string{"login.ok", "login.failed", "app.created"} {
		if err := log.Record(ctx, audit.Event{Action: a, Actor: "usr_a", Target: "usr_b", Data: map[string]any{"n": 1}}); err != nil {
			t.Fatal(err)
		}
	}
	p, err := log.List(ctx, audit.Filter{Action: "login.", Subject: "usr_b", Limit: 1})
	if err != nil || len(p.Events) != 1 || p.Next == "" || p.Events[0].Data["n"] != float64(1) {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := log.Prune(ctx); err != nil {
		t.Fatal(err)
	}
}
