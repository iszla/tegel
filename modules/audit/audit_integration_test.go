//go:build integration

package audit_test

import (
	"database/sql"
	"testing"

	"github.com/iszla/tegel/modules/audit"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	log := audit.New(app, postgres.New(app))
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

func TestPostgresAddsTenantColumn(t *testing.T) {
	url := containers.Postgres(t)
	old, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE tegel_audit (id TEXT PRIMARY KEY, time_ms BIGINT NOT NULL, action TEXT NOT NULL, actor TEXT NOT NULL,
target TEXT NOT NULL, ip TEXT NOT NULL, user_agent TEXT NOT NULL, request_id TEXT NOT NULL, data TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+url))
	log := audit.New(app, postgres.New(app))
	tegeltest.Start(t, app)
	if err := log.Record(tenant.With(ctx, "acme"), audit.Event{Action: "grant.added"}); err != nil {
		t.Fatal(err)
	}
	p, err := log.List(ctx, audit.Filter{Tenant: "acme"})
	if err != nil || len(p.Events) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
}
