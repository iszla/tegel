//go:build integration

package auth_test

import (
	"context"
	"database/sql"
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestTokensOnPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	tokens := auth.NewTokens(app, postgres.New(app))
	a := auth.New(app, tokens)
	app.Routes(func(r chi.Router) { r.With(a.Require()).Get("/me", whoami) })
	srv := tegeltest.Start(t, app)

	ctx := context.Background()
	tok, info, err := tokens.Issue(ctx, auth.TokenSpec{Principal: *agent, Label: "Backup agent"})
	if err != nil {
		t.Fatal(err)
	}
	if res := get(srv, "/me", "Authorization", "Bearer "+tok); res.Body != "anna's backup agent via token" {
		t.Fatalf("%+v", res)
	}
	if list, err := tokens.List(ctx, "1"); err != nil || len(list) != 1 || list[0].LastUsed.IsZero() {
		t.Fatalf("%+v %v", list, err)
	}
	if err := tokens.Revoke(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	if res := get(srv, "/me", "Authorization", "Bearer "+tok); res.Status != http.StatusUnauthorized {
		t.Fatalf("%+v", res)
	}
}

func TestTokensOnPostgresAddTenantColumn(t *testing.T) {
	url := containers.Postgres(t)
	old, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE tegel_api_tokens (id TEXT PRIMARY KEY, hash TEXT NOT NULL UNIQUE, subject TEXT NOT NULL,
label TEXT NOT NULL, principal TEXT NOT NULL, created_ms BIGINT NOT NULL, expires_ms BIGINT NOT NULL, last_used_ms BIGINT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+url))
	app.Use(tenantFromHeader)
	tokens := auth.NewTokens(app, postgres.New(app))
	a := auth.New(app, tokens)
	app.Routes(func(r chi.Router) { r.With(a.Require()).Get("/me", whoami) })
	srv := tegeltest.Start(t, app)
	tok, _, err := tokens.Issue(tenant.With(context.Background(), "acme"), auth.TokenSpec{Principal: *agent})
	if err != nil {
		t.Fatal(err)
	}
	if res := get(srv, "/me", "Authorization", "Bearer "+tok, "X-Tenant", "acme"); res.Status != http.StatusOK {
		t.Fatalf("%+v", res)
	}
	if res := get(srv, "/me", "Authorization", "Bearer "+tok, "X-Tenant", "globex"); res.Status != http.StatusUnauthorized {
		t.Fatalf("%+v", res)
	}
}
