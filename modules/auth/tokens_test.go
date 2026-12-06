package auth_test

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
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
	migrate.New(app, db, migrate.MustMerge(auth.Migrations))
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
	migrate.New(app, db, migrate.MustMerge(auth.Migrations))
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

// tenantFromHeader stands in for modules/tenant's resolver: it must run
// before auth so tokens can check the request's tenant.
func tenantFromHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.Header.Get("X-Tenant"); id != "" {
			r = r.WithContext(tenant.With(r.Context(), id))
		}
		next.ServeHTTP(w, r)
	})
}

func newTenantTokens(t *testing.T, path string) (*auth.Tokens, *tegeltest.Server) {
	t.Helper()
	app := tegeltest.New(t)
	app.Use(tenantFromHeader)
	d := sqlite.New(app, sqlite.WithPath(path))
	migrate.New(app, d, migrate.MustMerge(auth.Migrations))
	tokens := auth.NewTokens(app, d)
	a := auth.New(app, tokens)
	app.Routes(func(r chi.Router) { r.With(a.Require()).Get("/me", whoami) })
	return tokens, tegeltest.Start(t, app)
}

func TestTokensAreBoundToTheirTenant(t *testing.T) {
	tokens, srv := newTenantTokens(t, t.TempDir()+"/a.db")
	acme := tenant.With(context.Background(), "acme")
	tok, info, err := tokens.Issue(acme, auth.TokenSpec{Principal: *agent})
	if err != nil || info.Tenant != "acme" {
		t.Fatalf("%+v %v", info, err)
	}
	if res := get(srv, "/me", "Authorization", "Bearer "+tok, "X-Tenant", "acme"); res.Status != http.StatusOK {
		t.Fatalf("own tenant: %+v", res)
	}
	if res := get(srv, "/me", "Authorization", "Bearer "+tok, "X-Tenant", "globex"); res.Status != http.StatusUnauthorized {
		t.Fatalf("other tenant: %+v", res)
	}
	if res := get(srv, "/me", "Authorization", "Bearer "+tok); res.Status != http.StatusUnauthorized {
		t.Fatalf("no tenant: %+v", res)
	}

	// A token issued outside any tenant works everywhere, as before.
	global, _, _ := tokens.Issue(context.Background(), auth.TokenSpec{Principal: *agent})
	if res := get(srv, "/me", "Authorization", "Bearer "+global, "X-Tenant", "globex"); res.Status != http.StatusOK {
		t.Fatalf("global token: %+v", res)
	}

	// List shows the tokens of the tenant in ctx; without one, all of them.
	if list, _ := tokens.List(tenant.With(context.Background(), "globex"), "1"); len(list) != 0 {
		t.Fatalf("globex sees %+v", list)
	}
	if list, _ := tokens.List(acme, "1"); len(list) != 1 || list[0].ID != info.ID || list[0].Tenant != "acme" {
		t.Fatalf("acme sees %+v", list)
	}
	if list, _ := tokens.List(context.Background(), "1"); len(list) != 2 {
		t.Fatalf("all %+v", list)
	}
}

// A table from before tenant_id (tegel ≤ v0.3) fails start: the module
// never alters tables.
func TestOutdatedTokenTableFailsStart(t *testing.T) {
	path := t.TempDir() + "/a.db"
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE tegel_api_tokens (id TEXT PRIMARY KEY, hash TEXT NOT NULL UNIQUE, subject TEXT NOT NULL,
label TEXT NOT NULL, principal TEXT NOT NULL, created_ms BIGINT NOT NULL, expires_ms BIGINT NOT NULL, last_used_ms BIGINT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	app := tegeltest.New(t)
	auth.NewTokens(app, sqlite.New(app, sqlite.WithPath(path)))
	err = app.Start(context.Background())
	_ = app.Stop(context.Background())
	if err == nil || !strings.Contains(err.Error(), "tegel_api_tokens lacks columns tenant_id") {
		t.Fatalf("start: %v", err)
	}
}
