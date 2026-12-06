//go:build integration

package auth_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestTokensOnPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	d := postgres.New(app)
	migrate.New(app, d, migrate.MustMerge(auth.Migrations))
	tokens := auth.NewTokens(app, d)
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
