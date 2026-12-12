package oidc_test

import (
	"context"
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/oidc"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/tegeltest"
)

var _ auth.Directory = (*oidc.OIDC)(nil)

// setupUsers is setup with the user store and its subject check.
func setupUsers(t *testing.T, env ...string) (*app, *oidc.OIDC) {
	t.Helper()
	open := func(a *core.App) *db.DB { return sqlite.New(a) }
	return setupUsersOn(t, open, append([]string{"TEGEL_DB_PATH=" + filepath.Join(t.TempDir(), "test.db")}, env...)...)
}

func setupUsersOn(t *testing.T, open func(*core.App) *db.DB, env ...string) (*app, *oidc.OIDC) {
	t.Helper()
	p := newIDP(t)
	a := tegeltest.New(t, tegeltest.WithEnv(append([]string{
		"TEGEL_OIDC_ISSUER=" + p.URL,
		"TEGEL_OIDC_CLIENT_ID=shop",
		"TEGEL_OIDC_ROLES_CLAIM=realm_access.roles",
	}, env...)...))
	database := open(a)
	migrate.New(a, database, oidc.Migrations)
	tenant.New(a)
	sm := session.New(a)
	users := oidc.New(a, oidc.WithSession(sm), oidc.WithUserStore(database))
	au := auth.New(a, auth.Session(sm), users.Bearer())
	au.CheckSubjects(users.Active)
	a.Routes(func(r chi.Router) { r.With(au.Require()).Get("/me", whoami) })
	return &app{srv: tegeltest.Start(t, a), idp: p, jar: map[string]string{}}, users
}

func (p *idp) claim(k string, v any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.claims == nil {
		p.claims = map[string]any{}
	}
	p.claims[k] = v
}

func TestSignInRecordsTheUser(t *testing.T) {
	a, users := setupUsers(t)
	ctx := context.Background()
	a.idp.claim("preferred_username", "anna")
	a.login(t, "/auth/login")

	u, err := users.Get(ctx, "u-1")
	if err != nil || u.Name != "Anna Andersson" || u.Username != "anna" || u.Email != "anna@example.com" || !slices.Equal(u.Roles, []string{"admin"}) {
		t.Fatalf("got %+v, %v", u, err)
	}
	if u.Created.IsZero() || u.LastLogin.Before(u.Created) {
		t.Fatalf("times: %+v", u)
	}

	a.idp.claim("name", "Anna Berg")
	a.login(t, "/auth/login")
	again, err := users.Get(ctx, "u-1")
	if err != nil || again.Name != "Anna Berg" || !again.Created.Equal(u.Created) {
		t.Fatalf("after the second sign-in: %+v, %v", again, err)
	}
	if _, err := users.Get(ctx, "nobody"); err != oidc.ErrUserNotFound { //nolint:errorlint // returned as is
		t.Fatalf("unknown user: %v", err)
	}
}

func TestPeopleAreFoundByNameAndUsername(t *testing.T) {
	a, users := setupUsers(t)
	ctx := context.Background()
	for _, u := range []struct{ id, name, username string }{
		{"u-1", "Åsa Öberg", "asa_o"}, {"u-2", "Bert", "bert"}, {"u-3", "100% Cleo", "cleo"},
	} {
		a.idp.claim("sub", u.id)
		a.idp.claim("name", u.name)
		a.idp.claim("preferred_username", u.username)
		a.jar = map[string]string{}
		a.login(t, "/auth/login")
	}
	for q, want := range map[string][]string{
		"": {"u-3", "u-2", "u-1"}, "åSA": {"u-1"}, "ASA_": {"u-1"}, "e": {"u-3", "u-2", "u-1"}, "%": {"u-3"}, "_": {"u-1"}, "nobody": nil,
	} {
		found, err := users.SearchPeople(ctx, q, 10)
		var ids []string
		for _, p := range found {
			ids = append(ids, p.ID)
		}
		if err != nil || !slices.Equal(ids, want) {
			t.Errorf("%q: got %v, %v; want %v", q, ids, err, want)
		}
	}
	if found, _ := users.SearchPeople(ctx, "", 2); len(found) != 2 {
		t.Errorf("limit: got %d", len(found))
	}
	got, err := users.People(ctx, []string{"u-1", "u-1", "ghost", "u-2"})
	if err != nil || len(got) != 2 || got["u-1"].Name != "Åsa Öberg" || got["u-2"].Name != "Bert" {
		t.Fatalf("people: %+v, %v", got, err)
	}
	if got, err := users.People(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("no ids: %+v, %v", got, err)
	}
}

// Signing in again with fewer roles takes them from the user's other
// sessions too; roles in a fresh access token stand.
func TestActiveDropsRolesLostAtTheLastSignIn(t *testing.T) {
	a, users := setupUsers(t)
	ctx := context.Background()
	a.login(t, "/auth/login")

	p := &auth.Principal{Subject: "u-1", Scheme: "session", Roles: []string{"admin", "stale"}}
	if err := users.Active(ctx, p); err != nil || !slices.Equal(p.Roles, []string{"admin"}) {
		t.Fatalf("session: %v %v", p.Roles, err)
	}
	p = &auth.Principal{Subject: "u-1", Scheme: "oidc", Roles: []string{"new"}}
	if err := users.Active(ctx, p); err != nil || !slices.Equal(p.Roles, []string{"new"}) {
		t.Fatalf("access token: %v %v", p.Roles, err)
	}
	p = &auth.Principal{Subject: "app-1", Scheme: "session", Roles: []string{"x"}}
	if err := users.Active(ctx, p); err != nil || !slices.Equal(p.Roles, []string{"x"}) {
		t.Fatalf("unknown subject: %v %v", p.Roles, err)
	}

	a.jar = map[string]string{} // no session: the token alone
	tok := a.idp.sign(map[string]any{"aud": "shop", "sub": "u-1", "name": "Anna", "realm_access": map[string]any{"roles": []string{"fresh"}}})
	if _, body := a.do(t, http.MethodGet, "/me", "Authorization", "Bearer "+tok); body != "Anna via oidc roles=fresh email=" {
		t.Fatalf("through auth: %s", body)
	}
}

func TestSignInURL(t *testing.T) {
	_, users := setupUsers(t, "TEGEL_OIDC_LOGIN_PATH=/in")
	if got := users.SignInURL(); got != "/in" {
		t.Fatalf("got %q", got)
	}
}

// In tenant path mode the browser comes back under the tenant's prefix, so
// the callback keeps the tenant it started from.
func TestCallbackKeepsTheTenantPrefix(t *testing.T) {
	a, _ := setupUsers(t, "TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS=acme")
	res, _ := a.do(t, http.MethodGet, "/acme/auth/login?return_to=/acme/tracker")
	res, _ = a.do(t, http.MethodGet, res.Header.Get("Location"))
	cb := res.Header.Get("Location")
	if want := a.srv.URL + "/acme/auth/callback?"; len(cb) < len(want) || cb[:len(want)] != want {
		t.Fatalf("callback %s", cb)
	}
	res, body := a.do(t, http.MethodGet, cb)
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/acme/tracker" {
		t.Fatalf("%d %s %s", res.StatusCode, res.Header.Get("Location"), body)
	}
}

func TestUsersNeedTheStore(t *testing.T) {
	a := tegeltest.New(t, tegeltest.WithEnv("TEGEL_OIDC_ISSUER=http://127.0.0.1:1", "TEGEL_OIDC_CLIENT_ID=shop"))
	o := oidc.New(a, oidc.WithSession(session.New(a)))
	if _, err := o.SearchPeople(context.Background(), "", 1); err == nil {
		t.Fatal("want an error without WithUserStore")
	}
	if err := o.Active(context.Background(), &auth.Principal{Subject: "u-1"}); err != nil {
		t.Fatalf("Active has nothing to say without a store: %v", err)
	}
}
