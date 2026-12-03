package auth_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/tegeltest"
)

type tokenEnv struct {
	srv    *tegeltest.Server
	tokens *auth.Tokens
	now    time.Time
}

func newTokens(t *testing.T, opts ...auth.TokenOption) *tokenEnv {
	t.Helper()
	e := &tokenEnv{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	app := tegeltest.New(t)
	db := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/a.db"))
	opts = append([]auth.TokenOption{auth.WithTokenClock(func() time.Time { return e.now })}, opts...)
	e.tokens = auth.NewTokens(app, db, opts...)
	a := auth.New(app, e.tokens)
	app.Routes(func(r chi.Router) {
		r.With(a.Require(auth.Roles("device"))).Get("/sync", whoami)
	})
	e.srv = tegeltest.Start(t, app)
	return e
}

func (e *tokenEnv) call(token string) tegeltest.Response {
	return get(e.srv, "/sync", "Authorization", "Bearer "+token)
}

func TestIssuedTokenAuthenticatesUntilRevoked(t *testing.T) {
	e := newTokens(t)
	ctx := context.Background()
	tok, info, err := e.tokens.Issue(ctx, auth.TokenSpec{Principal: *agent, Label: "Backup agent"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tok, "tok_") || len(tok) < 40 || info.ID == "" || info.Label != "Backup agent" {
		t.Fatalf("token %q info %+v", tok, info)
	}
	if res := e.call(tok); res.Body != "anna's backup agent via token" {
		t.Fatalf("%+v", res)
	}

	list, err := e.tokens.List(ctx, "1")
	if err != nil || len(list) != 1 || list[0].ID != info.ID || list[0].LastUsed.IsZero() {
		t.Fatalf("list %+v %v", list, err)
	}

	if err := e.tokens.Revoke(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	if res := e.call(tok); res.Status != http.StatusUnauthorized {
		t.Fatalf("revoked token still works: %+v", res)
	}
}

func TestTokensExpire(t *testing.T) {
	e := newTokens(t)
	tok, _, err := e.tokens.Issue(context.Background(), auth.TokenSpec{Principal: *agent, Expires: e.now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if res := e.call(tok); res.Status != http.StatusOK {
		t.Fatalf("%+v", res)
	}
	e.now = e.now.Add(2 * time.Hour)
	if res := e.call(tok); res.Status != http.StatusUnauthorized {
		t.Fatalf("expired token works: %+v", res)
	}
}

func TestForeignBearerTokensAreLeftToOtherAuthenticators(t *testing.T) {
	app := tegeltest.New(t)
	db := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/a.db"))
	a := auth.New(app, auth.NewTokens(app, db), staticBearer())
	app.Routes(func(r chi.Router) { r.With(a.Require()).Get("/me", whoami) })
	srv := tegeltest.Start(t, app)
	if res := get(srv, "/me", "Authorization", "Bearer good-anna"); res.Body != "anna via bearer" {
		t.Fatalf("%+v", res)
	}
	if res := get(srv, "/me", "Authorization", "Bearer tok_forged"); res.Status != http.StatusUnauthorized {
		t.Fatalf("%+v", res)
	}
}

func TestRevokeAllAndCustomPrefix(t *testing.T) {
	e := newTokens(t, auth.WithTokenPrefix("app_"))
	ctx := context.Background()
	a, _, _ := e.tokens.Issue(ctx, auth.TokenSpec{Principal: *agent})
	b, _, _ := e.tokens.Issue(ctx, auth.TokenSpec{Principal: *agent})
	if !strings.HasPrefix(a, "app_") {
		t.Fatalf("prefix %q", a)
	}
	n, err := e.tokens.RevokeAll(ctx, "1")
	if err != nil || n != 2 {
		t.Fatalf("revoke all: %d %v", n, err)
	}
	for _, tok := range []string{a, b} {
		if res := e.call(tok); res.Status != http.StatusUnauthorized {
			t.Fatalf("%+v", res)
		}
	}
}

func TestTokensRequirePrincipalSubject(t *testing.T) {
	e := newTokens(t)
	if _, _, err := e.tokens.Issue(context.Background(), auth.TokenSpec{}); err == nil {
		t.Fatal("expected error")
	}
}
