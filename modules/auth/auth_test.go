package auth_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/tegeltest"
)

var (
	anna   = &auth.Principal{Subject: "1", Name: "anna", Roles: []string{"user", "admin"}}
	bert   = &auth.Principal{Subject: "2", Name: "bert", Roles: []string{"user"}}
	agent  = &auth.Principal{Subject: "1", Name: "anna's backup agent", Roles: []string{"device"}}
	errBad = errors.New("db down")
)

// staticBearer accepts "Bearer good-<name>" for a fixed set of principals.
func staticBearer() auth.Authenticator {
	users := map[string]*auth.Principal{"good-anna": anna, "good-bert": bert, "good-agent": agent}
	return auth.Bearer("bearer", func(_ context.Context, token string) (*auth.Principal, error) {
		if token == "boom" {
			return nil, errBad
		}
		if token == "idp-down" {
			return nil, fmt.Errorf("fetching keys: %w", auth.ErrUnavailable)
		}
		if p, ok := users[token]; ok {
			return p, nil
		}
		return nil, auth.ErrInvalidCredentials
	})
}

func basic() auth.Authenticator {
	return auth.Basic("dav", func(_ context.Context, user, pass string) (*auth.Principal, error) {
		if user == "anna" && pass == "secret" {
			return anna, nil
		}
		return nil, auth.ErrInvalidCredentials
	})
}

func whoami(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.From(r.Context())
	if !ok {
		_, _ = w.Write([]byte("anonymous"))
		return
	}
	_, _ = w.Write([]byte(p.Name + " via " + p.Scheme))
}

func setup(t *testing.T) *tegeltest.Server {
	t.Helper()
	app := tegeltest.New(t)
	a := auth.New(app, staticBearer(), basic())
	app.Routes(func(r chi.Router) {
		r.Get("/public", whoami)
		r.With(a.Require()).Get("/me", whoami)
		r.With(a.Require(auth.Roles("admin"))).Get("/admin", whoami)
		r.With(a.Require(auth.Roles("user"))).Get("/users-only", whoami)
		r.With(a.Require(auth.Schemes("dav"))).Get("/dav", whoami)
		r.With(a.Require(auth.Challenge("bearer"))).Get("/api", whoami)
	})
	return tegeltest.Start(t, app)
}

func get(srv *tegeltest.Server, path string, header ...string) tegeltest.Response {
	req := srv.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	return srv.Do(req)
}

func TestAnonymousRequestsPassThroughPublicRoutes(t *testing.T) {
	srv := setup(t)
	if res := get(srv, "/public"); res.Body != "anonymous" {
		t.Fatalf("%+v", res)
	}
	if res := get(srv, "/public", "Authorization", "Bearer good-anna"); res.Body != "anna via bearer" {
		t.Fatalf("%+v", res)
	}
}

func TestRequireAnswers401WithChallenges(t *testing.T) {
	srv := setup(t)
	res := get(srv, "/me")
	if res.Status != http.StatusUnauthorized || res.Header.Get("Content-Type") != "application/problem+json" {
		t.Fatalf("%+v", res)
	}
	got := strings.Join(res.Header.Values("WWW-Authenticate"), "|")
	if got != `Bearer|Basic realm="dav", charset="UTF-8"` {
		t.Fatalf("challenges %q", got)
	}
	if res := get(srv, "/api"); strings.Join(res.Header.Values("WWW-Authenticate"), "|") != "Bearer" {
		t.Fatalf("api challenges %v", res.Header.Values("WWW-Authenticate"))
	}
	if res := get(srv, "/dav"); !strings.HasPrefix(res.Header.Get("WWW-Authenticate"), "Basic") || len(res.Header.Values("WWW-Authenticate")) != 1 {
		t.Fatalf("dav challenges %v", res.Header.Values("WWW-Authenticate"))
	}
}

func TestInvalidCredentialsAre401EvenOnPublicRoutes(t *testing.T) {
	srv := setup(t)
	for _, h := range []string{"Bearer nope", "Basic " + "YW5uYTp3cm9uZw=="} { // anna:wrong
		if res := get(srv, "/public", "Authorization", h); res.Status != http.StatusUnauthorized {
			t.Errorf("%s: %+v", h, res)
		}
	}
}

func TestAuthenticatorFailureIs500(t *testing.T) {
	srv := setup(t)
	if res := get(srv, "/public", "Authorization", "Bearer boom"); res.Status != http.StatusInternalServerError || strings.Contains(res.Body, "db down") {
		t.Fatalf("%+v", res)
	}
}

func TestUnavailableAuthenticatorIs503(t *testing.T) {
	srv := setup(t)
	if res := get(srv, "/public", "Authorization", "Bearer idp-down"); res.Status != http.StatusServiceUnavailable {
		t.Fatalf("%+v", res)
	}
}

func TestRolesAndSchemes(t *testing.T) {
	srv := setup(t)
	cases := []struct {
		path, auth string
		want       int
	}{
		{"/admin", "Bearer good-anna", 200},
		{"/admin", "Bearer good-bert", 403},
		{"/users-only", "Bearer good-agent", 403},
		{"/users-only", "Bearer good-bert", 200},
		{"/dav", "Basic YW5uYTpzZWNyZXQ=", 200}, // anna:secret
		{"/dav", "Bearer good-anna", 403},
	}
	for _, c := range cases {
		res := get(srv, c.path, "Authorization", c.auth)
		if res.Status != c.want {
			t.Errorf("%s with %s: %d %s", c.path, c.auth, res.Status, res.Body)
		}
		if c.want == 403 && res.Header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("403 must be a problem")
		}
	}
}

func TestSessionLoginAndLogout(t *testing.T) {
	app := tegeltest.New(t)
	sm := session.New(app)
	a := auth.New(app, auth.Session(sm))
	app.Routes(func(r chi.Router) {
		r.Post("/login", func(w http.ResponseWriter, r *http.Request) {
			if err := auth.Login(r.Context(), anna); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
		})
		r.Post("/logout", func(_ http.ResponseWriter, r *http.Request) { auth.Logout(r.Context()) })
		r.With(a.Require(auth.Roles("admin"))).Get("/me", whoami)
	})
	srv := tegeltest.Start(t, app)

	res := srv.Do(srv.NewRequest(http.MethodPost, "/login", nil))
	cookies := (&http.Response{Header: res.Header}).Cookies()
	if len(cookies) != 1 {
		t.Fatalf("login: %+v", res)
	}
	withCookie := func(method, path string) tegeltest.Response {
		req := srv.NewRequest(method, path, nil)
		req.AddCookie(&http.Cookie{Name: cookies[0].Name, Value: cookies[0].Value})
		return srv.Do(req)
	}
	if res := withCookie(http.MethodGet, "/me"); res.Body != "anna via session" {
		t.Fatalf("me: %+v", res)
	}
	if n, err := sm.DestroyOwner(context.Background(), anna.Subject, nil); err != nil || n != 1 {
		t.Fatalf("login must set the session owner: %d %v", n, err)
	}
	res = srv.Do(srv.NewRequest(http.MethodPost, "/login", nil))
	cookies = (&http.Response{Header: res.Header}).Cookies()
	withCookie(http.MethodPost, "/logout")
	if res := withCookie(http.MethodGet, "/me"); res.Status != http.StatusUnauthorized {
		t.Fatalf("after logout: %+v", res)
	}
	// A session cookie isn't an Authorization header, so no challenge that
	// would make the browser pop up a login dialog.
	if res := withCookie(http.MethodGet, "/me"); res.Header.Get("WWW-Authenticate") != "" {
		t.Fatalf("challenge %q", res.Header.Get("WWW-Authenticate"))
	}
}

// A browser holding the session of a user who was since rejected (deleted,
// disabled) is anonymous, not locked out: public pages, login and logout
// keep working.
func TestRejectedSessionPrincipalIsAnonymous(t *testing.T) {
	app := tegeltest.New(t)
	sm := session.New(app)
	a := auth.New(app, auth.Session(sm), staticBearer())
	a.CheckSubjects(func(_ context.Context, p *auth.Principal) error {
		if p.Name == "bert" {
			return auth.ErrInvalidCredentials
		}
		return nil
	})
	app.Routes(func(r chi.Router) {
		r.Post("/login/{name}", func(w http.ResponseWriter, r *http.Request) {
			p := map[string]*auth.Principal{"anna": anna, "bert": bert}[chi.URLParam(r, "name")]
			if err := auth.Login(r.Context(), p); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
		})
		r.Post("/logout", func(_ http.ResponseWriter, r *http.Request) { auth.Logout(r.Context()) })
		r.Get("/public", whoami)
		r.With(a.Require()).Get("/me", whoami)
	})
	srv := tegeltest.Start(t, app)
	do := func(method, path string, c *http.Cookie, header ...string) (tegeltest.Response, *http.Cookie) {
		req := srv.NewRequest(method, path, nil)
		if c != nil {
			req.AddCookie(c)
		}
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		res := srv.Do(req)
		cookies := (&http.Response{Header: res.Header}).Cookies()
		if len(cookies) == 0 {
			return res, nil
		}
		return res, cookies[0]
	}
	_, bertCookie := do(http.MethodPost, "/login/bert", nil)
	if bertCookie == nil {
		t.Fatal("login: no cookie")
	}
	if res, _ := do(http.MethodGet, "/public", bertCookie); res.Status != http.StatusOK || res.Body != "anonymous" {
		t.Fatalf("public: %+v", res)
	}
	if res, _ := do(http.MethodGet, "/me", bertCookie); res.Status != http.StatusUnauthorized {
		t.Fatalf("me: %+v", res)
	}
	// Other credentials still count.
	if res, _ := do(http.MethodGet, "/me", bertCookie, "Authorization", "Bearer good-anna"); res.Body != "anna via bearer" {
		t.Fatalf("bearer next to a rejected session: %+v", res)
	}
	if res, c := do(http.MethodPost, "/logout", bertCookie); res.Status != http.StatusOK || c == nil || c.MaxAge >= 0 {
		t.Fatalf("logout: %+v %v", res, c)
	}
	_, bertCookie = do(http.MethodPost, "/login/bert", nil)
	res, annaCookie := do(http.MethodPost, "/login/anna", bertCookie)
	if res.Status != http.StatusOK || annaCookie == nil {
		t.Fatalf("login over a rejected session: %+v", res)
	}
	if res, _ := do(http.MethodGet, "/me", annaCookie); res.Body != "anna via session" {
		t.Fatalf("me after login: %+v", res)
	}
}

func TestPrincipalHelpers(t *testing.T) {
	if !anna.HasRole("admin") || bert.HasRole("admin") || !bert.HasAnyRole("x", "user") {
		t.Fatal("roles")
	}
	ctx := auth.WithPrincipal(context.Background(), bert)
	if p, ok := auth.From(ctx); !ok || p.Name != "bert" {
		t.Fatal("WithPrincipal")
	}
	b, _ := json.Marshal(anna)
	if !strings.Contains(string(b), `"subject":"1"`) {
		t.Fatalf("json %s", b)
	}
}

func TestNoAuthenticatorsIsAConfigError(t *testing.T) {
	app := tegeltest.New(t)
	auth.New(app)
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "authenticator") {
		t.Fatalf("err %v", err)
	}
}

func TestDuplicateSchemeNamesAreAConfigError(t *testing.T) {
	app := tegeltest.New(t)
	auth.New(app, staticBearer(), staticBearer())
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "bearer") {
		t.Fatalf("err %v", err)
	}
}

func TestCheckSubjectsRefusesPrincipalsItRejects(t *testing.T) {
	app := tegeltest.New(t)
	a := auth.New(app, staticBearer(), basic())
	a.CheckSubjects(func(_ context.Context, p *auth.Principal) error {
		switch p.Name {
		case "bert":
			return auth.ErrInvalidCredentials
		case "anna's backup agent":
			return errBad
		}
		return nil
	})
	app.Routes(func(r chi.Router) { r.Get("/public", whoami) })
	srv := tegeltest.Start(t, app)
	if res := get(srv, "/public", "Authorization", "Bearer good-anna"); res.Body != "anna via bearer" {
		t.Fatalf("anna: %+v", res)
	}
	if res := get(srv, "/public", "Authorization", "Bearer good-bert"); res.Status != http.StatusUnauthorized {
		t.Fatalf("bert: %+v", res)
	}
	if res := get(srv, "/public", "Authorization", "Bearer good-agent"); res.Status != http.StatusInternalServerError {
		t.Fatalf("agent: %+v", res)
	}
}

// Without the session middleware nothing would be saved, so a login that
// "succeeded" would leave every following request anonymous.
func TestLoginWithoutSessionMiddlewareFails(t *testing.T) {
	if err := auth.Login(context.Background(), anna); err == nil || !strings.Contains(err.Error(), "session.New") {
		t.Fatalf("login outside the session middleware: %v", err)
	}
}
