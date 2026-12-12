package oidc_test

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/oidc"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/tegeltest"
)

const (
	evLogout   = "http://schemas.openid.net/event/backchannel-logout"
	evDisabled = "https://schemas.openid.net/secevent/risc/event-type/account-disabled"
	evEnabled  = "https://schemas.openid.net/secevent/risc/event-type/account-enabled"
	evPurged   = "https://schemas.openid.net/secevent/risc/event-type/account-purged"
	evClaims   = "https://schemas.openid.net/secevent/caep/event-type/token-claims-change"
)

type none = map[string]any

// bcApp is an app with sessions, the user store and API tokens.
type bcApp struct {
	*app
	users   *oidc.OIDC
	tokens  *auth.Tokens
	deleted []string
}

func setupBackchannel(t *testing.T, env ...string) *bcApp {
	t.Helper()
	p := newIDP(t)
	a := tegeltest.New(t, tegeltest.WithEnv(append([]string{
		"TEGEL_DB_PATH=" + filepath.Join(t.TempDir(), "test.db"),
		"TEGEL_OIDC_ISSUER=" + p.URL, "TEGEL_OIDC_CLIENT_ID=shop", "TEGEL_OIDC_ROLES_CLAIM=realm_access.roles",
	}, env...)...))
	database := sqlite.New(a)
	migrate.New(a, database, withTokenTable(t))
	b := &bcApp{}
	sm := session.New(a)
	b.users = oidc.New(a, oidc.WithSession(sm), oidc.WithUserStore(database))
	b.tokens = auth.NewTokens(a, database)
	au := auth.New(a, auth.Session(sm), b.tokens, b.users.Bearer())
	au.CheckSubjects(b.users.Active)
	b.users.OnDelete(func(ctx context.Context, id string) error {
		b.deleted = append(b.deleted, id)
		return b.tokens.RevokeSubject(ctx, id)
	})
	a.Routes(func(r chi.Router) { r.With(au.Require()).Get("/me", whoami) })
	b.app = &app{srv: tegeltest.Start(t, a), idp: p, jar: map[string]string{}}
	return b
}

// withTokenTable is oidc's migrations and the API tokens table.
func withTokenTable(t *testing.T) fstest.MapFS {
	t.Helper()
	out := fstest.MapFS{}
	add := func(src fs.FS, from, to string) {
		b, err := fs.ReadFile(src, "migrations/"+from)
		if err != nil {
			t.Fatal(err)
		}
		out["migrations/"+to] = &fstest.MapFile{Data: b}
	}
	add(oidc.Migrations, "V1__auth_oidc_init.sql", "V1__auth_oidc_init.sql")
	add(oidc.Migrations, "V2__auth_oidc_status.sql", "V2__auth_oidc_status.sql")
	add(auth.Migrations, "V1__auth_tokens_init.sql", "V3__auth_tokens_init.sql")
	return out
}

func (b *bcApp) message(claims, events map[string]any) string {
	full := map[string]any{"aud": "shop", "sub": "u-1", "jti": "j-1", "events": events}
	for k, v := range claims {
		if v == nil {
			delete(full, k)
			continue
		}
		full[k] = v
	}
	return b.idp.sign(full)
}

// send posts a logout token the way a provider does: no cookies, no Origin.
func (b *bcApp) send(t *testing.T, token string) (int, http.Header) {
	t.Helper()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, b.srv.URL+"/auth/backchannel-logout",
		strings.NewReader(url.Values{"logout_token": {token}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode, res.Header
}

func (b *bcApp) ok(t *testing.T, claims, events map[string]any) {
	t.Helper()
	if status, h := b.send(t, b.message(claims, events)); status != http.StatusOK || h.Get("Cache-Control") != "no-store" {
		t.Fatalf("got %d %v", status, h)
	}
}

func (b *bcApp) me(t *testing.T) int {
	t.Helper()
	res, _ := b.do(t, http.MethodGet, "/me")
	return res.StatusCode
}

func (b *bcApp) withToken(t *testing.T, tok string) (int, string) {
	t.Helper()
	jar := b.jar
	b.jar = map[string]string{}
	defer func() { b.jar = jar }()
	res, body := b.do(t, http.MethodGet, "/me", "Authorization", "Bearer "+tok)
	return res.StatusCode, body
}

func (b *bcApp) issue(t *testing.T, roles ...string) string {
	t.Helper()
	tok, _, err := b.tokens.Issue(context.Background(), auth.TokenSpec{Principal: auth.Principal{Subject: "u-1", Name: "Anna", Roles: roles}})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// A plain logout ends the user's sessions, on every device, and nothing
// else: API tokens aren't sessions.
func TestBackchannelLogoutEndsSessions(t *testing.T) {
	b := setupBackchannel(t)
	b.login(t, "/auth/login")
	phone := b.jar
	b.jar = map[string]string{}
	b.login(t, "/auth/login")
	tok := b.issue(t, "admin")
	if b.me(t) != http.StatusOK {
		t.Fatal("not signed in")
	}
	b.ok(t, nil, none{evLogout: none{}})
	if got := b.me(t); got != http.StatusUnauthorized {
		t.Fatalf("session still works: %d", got)
	}
	b.jar = phone
	if got := b.me(t); got != http.StatusUnauthorized {
		t.Fatalf("other session still works: %d", got)
	}
	if got, _ := b.withToken(t, tok); got != http.StatusOK {
		t.Fatalf("API token: %d", got)
	}
	b.ok(t, none{"sub": "someone-else"}, none{evLogout: none{}})
}

func TestDisabledUserIsBlockedUntilEnabled(t *testing.T) {
	b := setupBackchannel(t)
	ctx := context.Background()
	b.login(t, "/auth/login")
	tok := b.issue(t, "admin")
	b.ok(t, nil, none{evLogout: none{}, evDisabled: none{}})
	if got := b.me(t); got != http.StatusUnauthorized {
		t.Fatalf("session: %d", got)
	}
	if got, _ := b.withToken(t, tok); got != http.StatusUnauthorized {
		t.Fatalf("API token while disabled: %d", got)
	}
	if u, err := b.users.Get(ctx, "u-1"); err != nil || u.Status != oidc.StatusDisabled {
		t.Fatalf("%+v %v", u, err)
	}
	b.ok(t, nil, none{evLogout: none{}, evEnabled: none{}})
	if got, _ := b.withToken(t, tok); got != http.StatusOK {
		t.Fatalf("API token after enabling: %d", got)
	}
	if len(b.deleted) != 0 {
		t.Fatalf("deleted %v", b.deleted)
	}
}

// A provider that doesn't announce enabling lets the user sign in again.
func TestSigningInUnblocks(t *testing.T) {
	b := setupBackchannel(t)
	b.login(t, "/auth/login")
	tok := b.issue(t, "admin")
	b.ok(t, none{"iat": time.Now().Add(-time.Minute).Unix()}, none{evLogout: none{}, evDisabled: none{}})
	b.jar = map[string]string{}
	b.login(t, "/auth/login")
	if got := b.me(t); got != http.StatusOK {
		t.Fatalf("session: %d", got)
	}
	if got, _ := b.withToken(t, tok); got != http.StatusOK {
		t.Fatalf("API token: %d", got)
	}
}

// A sign-in that was under way when the user was disabled doesn't undo it.
func TestSignInOlderThanTheBlockDoesNotUnblock(t *testing.T) {
	b := setupBackchannel(t)
	b.login(t, "/auth/login")
	b.ok(t, none{"iat": time.Now().Add(30 * time.Second).Unix()}, none{evLogout: none{}, evDisabled: none{}})
	b.jar = map[string]string{}
	b.login(t, "/auth/login")
	if got := b.me(t); got != http.StatusUnauthorized {
		t.Fatalf("got %d", got)
	}
}

func TestDeletedUserLosesTokensForGood(t *testing.T) {
	b := setupBackchannel(t)
	ctx := context.Background()
	b.login(t, "/auth/login")
	tok := b.issue(t, "admin")
	b.ok(t, nil, none{evLogout: none{}, evPurged: none{}})
	if got := b.me(t); got != http.StatusUnauthorized {
		t.Fatalf("session: %d", got)
	}
	if got, _ := b.withToken(t, tok); got != http.StatusUnauthorized {
		t.Fatalf("API token: %d", got)
	}
	if left, err := b.tokens.List(ctx, "u-1"); err != nil || len(left) != 0 {
		t.Fatalf("tokens left: %v %v", left, err)
	}
	b.ok(t, nil, none{evLogout: none{}, evEnabled: none{}})
	if got, _ := b.withToken(t, tok); got != http.StatusUnauthorized {
		t.Fatalf("API token came back: %d", got)
	}
	// The name stays for what they wrote, but nobody can pick them anymore.
	if p, err := b.users.People(ctx, []string{"u-1"}); err != nil || p["u-1"].Name != "Anna Andersson" {
		t.Fatalf("%v %v", p, err)
	}
	if found, err := b.users.SearchPeople(ctx, "anna", 10); err != nil || len(found) != 0 {
		t.Fatalf("%v %v", found, err)
	}
}

func TestChangedRolesApplyAtOnce(t *testing.T) {
	b := setupBackchannel(t)
	ctx := context.Background()
	b.login(t, "/auth/login")
	tok := b.issue(t, "admin")
	roles := func(r ...string) none {
		return none{evLogout: none{}, evClaims: none{"claims": none{"realm_access": none{"roles": r}}}}
	}
	b.ok(t, nil, roles("editor"))
	if got := b.me(t); got != http.StatusUnauthorized {
		t.Fatalf("the session keeps its old roles: %d", got)
	}
	if u, _ := b.users.Get(ctx, "u-1"); !slices.Equal(u.Roles, []string{"editor"}) {
		t.Fatalf("stored roles %v", u.Roles)
	}
	if _, body := b.withToken(t, tok); !strings.Contains(body, "roles= ") {
		t.Fatalf("the API token keeps the removed role: %s", body)
	}
	b.ok(t, nil, roles())
	if u, _ := b.users.Get(ctx, "u-1"); len(u.Roles) != 0 {
		t.Fatalf("stored roles %v", u.Roles)
	}
	// Claims without the roles claim say nothing about roles.
	b.ok(t, nil, roles("editor"))
	b.ok(t, nil, none{evLogout: none{}, evClaims: none{"claims": none{"locale": "sv"}}})
	if u, _ := b.users.Get(ctx, "u-1"); !slices.Equal(u.Roles, []string{"editor"}) {
		t.Fatalf("stored roles %v", u.Roles)
	}
}

// Messages may arrive out of order; an older one doesn't undo a newer.
func TestOlderMessageDoesNotUnblock(t *testing.T) {
	b := setupBackchannel(t)
	b.login(t, "/auth/login")
	now := time.Now()
	b.ok(t, none{"iat": now.Unix()}, none{evLogout: none{}, evDisabled: none{}})
	b.ok(t, none{"iat": now.Add(-time.Minute).Unix()}, none{evLogout: none{}, evEnabled: none{}})
	if u, _ := b.users.Get(context.Background(), "u-1"); u.Status != oidc.StatusDisabled {
		t.Fatalf("status %q", u.Status)
	}
}

func TestBackchannelLogoutRefusesOtherTokens(t *testing.T) {
	b := setupBackchannel(t)
	b.login(t, "/auth/login")
	logout := none{evLogout: none{}}
	other := newIDP(t)
	for name, tok := range map[string]string{
		"empty":          "",
		"garbage":        "a.b.c",
		"ID token":       b.message(none{"events": nil, "nonce": "n"}, nil),
		"nonce":          b.message(none{"nonce": "n"}, logout),
		"no event":       b.message(nil, none{evDisabled: none{}}),
		"no subject":     b.message(none{"sub": nil, "sid": "s-1"}, logout),
		"other audience": b.message(none{"aud": "else"}, logout),
		"expired":        b.message(none{"exp": time.Now().Add(-time.Hour).Unix()}, logout),
		"other issuer":   other.sign(map[string]any{"aud": "shop", "sub": "u-1", "events": logout}),
		"forged":         other.sign(map[string]any{"iss": b.idp.URL, "aud": "shop", "sub": "u-1", "events": logout}),
	} {
		if status, h := b.send(t, tok); status != http.StatusBadRequest || h.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d", name, status)
		}
	}
	if b.me(t) != http.StatusOK {
		t.Fatal("a refused token ended the session")
	}
	// Nor is a logout token good for calling the API.
	if got, _ := b.withToken(t, b.message(nil, logout)); got != http.StatusUnauthorized {
		t.Fatalf("logout token as access token: %d", got)
	}
}

func TestBackchannelLogoutCanBeTurnedOff(t *testing.T) {
	b := setupBackchannel(t, "TEGEL_OIDC_BACKCHANNEL_LOGOUT=false")
	if status, _ := b.send(t, b.message(nil, none{evLogout: none{}})); status != http.StatusNotFound {
		t.Fatalf("got %d", status)
	}
}
