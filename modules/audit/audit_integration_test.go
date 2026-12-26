//go:build integration

package audit_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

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

func TestPostgresKeepsTheOrderOfTheSameMoment(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	d := postgres.New(app)
	migrate.New(app, d, migrate.MustMerge(audit.Migrations))
	now := time.Now()
	log := audit.New(app, d, audit.WithClock(func() time.Time { return now }))
	tegeltest.Start(t, app)
	keepsOrder(t, log)
}

// Postgres rejects invalid UTF-8 in text columns, so a client must not be
// able to suppress audit events with a crafted User-Agent.
func TestPostgresInvalidUTF8UserAgent(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	d := postgres.New(app)
	migrate.New(app, d, migrate.MustMerge(audit.Migrations))
	log := audit.New(app, d)
	var recErr error
	app.Routes(func(r chi.Router) {
		r.Post("/act", func(w http.ResponseWriter, r *http.Request) {
			recErr = log.Record(r.Context(), audit.Event{Action: "authz.granted", Target: "user:x"})
			w.WriteHeader(http.StatusNoContent)
		})
	})
	srv := tegeltest.Start(t, app)
	req := srv.NewRequest(http.MethodPost, "/act", nil)
	req.Header.Set("User-Agent", "evil\xff\xfe")
	srv.Do(req)
	if recErr != nil {
		t.Fatalf("record: %v", recErr)
	}
	if err := log.Record(ctx, audit.Event{Action: "x", Actor: "a\x00b"}); err != nil {
		t.Fatalf("record NUL: %v", err)
	}
}
