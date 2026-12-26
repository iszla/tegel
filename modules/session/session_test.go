package session_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/tegeltest"
)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type env struct {
	srv   *tegeltest.Server
	clock *clock
	store *recordingStore
}

// recordingStore wraps the memory store and records the keys it sees.
type recordingStore struct {
	session.Store
	mu   sync.Mutex
	keys []string
}

func (r *recordingStore) Save(ctx context.Context, key string, rec session.Record) error {
	r.mu.Lock()
	r.keys = append(r.keys, key)
	r.mu.Unlock()
	return r.Store.Save(ctx, key, rec)
}

func (r *recordingStore) saves() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.keys)
}

func setup(t *testing.T, opts ...tegeltest.Option) *env {
	t.Helper()
	e := &env{clock: &clock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}}
	app := tegeltest.New(t, opts...)
	e.store = &recordingStore{Store: session.NewMemoryStore()}
	session.New(app, session.WithStore(e.store), session.WithClock(e.clock.Now))
	routes(app)
	e.srv = tegeltest.Start(t, app)
	return e
}

func routes(app *core.App) {
	app.Routes(func(r chi.Router) {
		r.Get("/noop", func(http.ResponseWriter, *http.Request) {})
		r.Post("/login/{user}", func(w http.ResponseWriter, r *http.Request) {
			s := session.From(r.Context())
			s.Renew()
			if err := s.Set("user", chi.URLParam(r, "user")); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		r.Get("/me", func(w http.ResponseWriter, r *http.Request) {
			user, ok := session.Get[string](session.From(r.Context()), "user")
			if !ok {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(user))
		})
		r.Post("/logout", func(w http.ResponseWriter, r *http.Request) {
			session.From(r.Context()).Destroy()
		})
		r.Post("/attempt", func(w http.ResponseWriter, r *http.Request) {
			s := session.From(r.Context())
			s.ExpireWithin(10 * time.Minute)
			_ = s.Set("attempt", 1)
		})
		r.Get("/attempt", func(w http.ResponseWriter, r *http.Request) {
			if n, ok := session.Get[int](session.From(r.Context()), "attempt"); ok {
				_, _ = fmt.Fprint(w, n)
			}
		})
		r.Post("/counter", func(w http.ResponseWriter, r *http.Request) {
			s := session.From(r.Context())
			n, _ := session.Get[int](s, "n")
			_ = s.Set("n", n+1)
			s.Delete("user")
			_, _ = w.Write([]byte("ok"))
		})
	})
}

func (e *env) do(method, path, cookie string) (tegeltest.Response, *http.Cookie) {
	req := e.srv.NewRequest(method, path, nil)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "__Host-session", Value: cookie})
	}
	res := e.srv.Do(req)
	for _, c := range (&http.Response{Header: res.Header}).Cookies() {
		if c.Name == "__Host-session" {
			return res, c
		}
	}
	return res, nil
}

func (e *env) login(t *testing.T) string {
	t.Helper()
	res, c := e.do(http.MethodPost, "/login/anna", "")
	if res.Status != http.StatusNoContent || c == nil {
		t.Fatalf("login: %+v", res)
	}
	return c.Value
}

func TestDestroyOwnerEndsOtherSessions(t *testing.T) {
	app := tegeltest.New(t)
	sm := session.New(app)
	app.Routes(func(r chi.Router) {
		r.Post("/login/{user}", func(w http.ResponseWriter, r *http.Request) {
			s := session.From(r.Context())
			s.Renew()
			s.SetOwner(chi.URLParam(r, "user"))
			w.WriteHeader(http.StatusNoContent)
		})
		r.Get("/me", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(session.From(r.Context()).Owner()))
		})
		r.Post("/logout-others", func(w http.ResponseWriter, r *http.Request) {
			s := session.From(r.Context())
			n, err := sm.DestroyOwner(r.Context(), s.Owner(), s)
			if err != nil || n != 2 {
				http.Error(w, fmt.Sprint(n, err), http.StatusInternalServerError)
			}
		})
	})
	e := &env{srv: tegeltest.Start(t, app)}
	var anna []string
	for range 3 {
		_, c := e.do(http.MethodPost, "/login/anna", "")
		anna = append(anna, c.Value)
	}
	_, bert := e.do(http.MethodPost, "/login/bert", "")
	if res, _ := e.do(http.MethodPost, "/logout-others", anna[0]); res.Status != http.StatusOK {
		t.Fatalf("logout others: %+v", res)
	}
	for i, tok := range anna {
		res, _ := e.do(http.MethodGet, "/me", tok)
		if want := map[bool]string{true: "anna", false: ""}[i == 0]; res.Body != want {
			t.Errorf("session %d: %q", i, res.Body)
		}
	}
	if res, _ := e.do(http.MethodGet, "/me", bert.Value); res.Body != "bert" {
		t.Fatalf("other owner logged out: %q", res.Body)
	}
}

func TestUntouchedSessionSetsNoCookieAndWritesNothing(t *testing.T) {
	e := setup(t)
	if res, c := e.do(http.MethodGet, "/noop", ""); c != nil || res.Status != http.StatusOK {
		t.Fatalf("cookie %v", c)
	}
	if res, _ := e.do(http.MethodGet, "/me", ""); res.Status != http.StatusUnauthorized {
		t.Fatalf("status %d", res.Status)
	}
	if e.store.saves() != 0 {
		t.Fatalf("%d saves", e.store.saves())
	}
}

func TestLoginCookieAttributesAndRoundTrip(t *testing.T) {
	e := setup(t)
	_, c := e.do(http.MethodPost, "/login/anna", "")
	if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
		t.Fatalf("cookie %+v", c)
	}
	if c.MaxAge != int((7 * 24 * time.Hour).Seconds()) {
		t.Fatalf("max-age %d", c.MaxAge)
	}
	if len(c.Value) < 40 {
		t.Fatalf("token too short: %q", c.Value)
	}
	if res, _ := e.do(http.MethodGet, "/me", c.Value); res.Body != "anna" {
		t.Fatalf("me: %+v", res)
	}
	for _, k := range e.store.keys {
		if strings.Contains(k, c.Value) || k == c.Value {
			t.Fatal("store must not see the raw token")
		}
	}
}

func TestRenewRotatesTokenAndKeepsData(t *testing.T) {
	e := setup(t)
	first := e.login(t)
	if res, _ := e.do(http.MethodPost, "/counter", first); res.Status != 200 {
		t.Fatal(res)
	}
	res, c := e.do(http.MethodPost, "/login/bert", first)
	if res.Status != http.StatusNoContent || c == nil || c.Value == first {
		t.Fatalf("renew: %+v %v", res, c)
	}
	if res, _ := e.do(http.MethodGet, "/me", first); res.Status != http.StatusUnauthorized {
		t.Fatalf("old token still valid: %+v", res)
	}
	if res, _ := e.do(http.MethodGet, "/me", c.Value); res.Body != "bert" {
		t.Fatalf("me %+v", res)
	}
}

func TestDestroyExpiresCookieAndDeletesSession(t *testing.T) {
	e := setup(t)
	tok := e.login(t)
	_, c := e.do(http.MethodPost, "/logout", tok)
	if c == nil || c.MaxAge >= 0 || c.Value != "" {
		t.Fatalf("logout cookie %+v", c)
	}
	if res, _ := e.do(http.MethodGet, "/me", tok); res.Status != http.StatusUnauthorized {
		t.Fatalf("still logged in: %+v", res)
	}
}

func TestUnknownTokenIsANewEmptySession(t *testing.T) {
	e := setup(t)
	if res, c := e.do(http.MethodGet, "/me", "forged"); res.Status != http.StatusUnauthorized || c != nil {
		t.Fatalf("res %+v cookie %v", res, c)
	}
}

func TestIdleTimeoutAndSlidingRefresh(t *testing.T) {
	e := setup(t, tegeltest.WithEnv("TEGEL_SESSION_IDLE_TIMEOUT=1h"))
	tok := e.login(t)
	saves := e.store.saves()

	// Reads within a minute don't rewrite the session.
	e.clock.Add(30 * time.Second)
	if res, c := e.do(http.MethodGet, "/me", tok); res.Body != "anna" || c != nil || e.store.saves() != saves {
		t.Fatalf("res %+v cookie %v saves %d", res, c, e.store.saves())
	}
	// Later reads slide the expiry and refresh the cookie.
	e.clock.Add(50 * time.Minute)
	if res, c := e.do(http.MethodGet, "/me", tok); res.Body != "anna" || c == nil || c.MaxAge != 3600 {
		t.Fatalf("res %+v cookie %v", res, c)
	}
	e.clock.Add(59 * time.Minute)
	if res, _ := e.do(http.MethodGet, "/me", tok); res.Body != "anna" {
		t.Fatalf("expired too early: %+v", res)
	}
	e.clock.Add(61 * time.Minute)
	if res, _ := e.do(http.MethodGet, "/me", tok); res.Status != http.StatusUnauthorized {
		t.Fatalf("idle session survived: %+v", res)
	}
}

func TestExpireWithinShortensOnlyThisSave(t *testing.T) {
	e := setup(t)
	_, c := e.do(http.MethodPost, "/attempt", "")
	if c == nil || c.MaxAge != 600 {
		t.Fatalf("short-lived cookie %+v", c)
	}
	// A later change, such as the login, gives the usual idle timeout.
	if _, c := e.do(http.MethodPost, "/login/anna", c.Value); c == nil || c.MaxAge != int((7*24*time.Hour).Seconds()) {
		t.Fatalf("after login %+v", c)
	}
	// Left alone, it ends after the short expiry.
	_, c = e.do(http.MethodPost, "/attempt", "")
	e.clock.Add(11 * time.Minute)
	if res, _ := e.do(http.MethodGet, "/attempt", c.Value); res.Body != "" {
		t.Fatalf("expired attempt still readable: %q", res.Body)
	}
}

func TestAbsoluteLifetimeCapsSliding(t *testing.T) {
	e := setup(t, tegeltest.WithEnv("TEGEL_SESSION_IDLE_TIMEOUT=1h", "TEGEL_SESSION_MAX_LIFETIME=2h"))
	tok := e.login(t)
	for range 3 {
		e.clock.Add(50 * time.Minute)
		e.do(http.MethodGet, "/me", tok)
	}
	if res, _ := e.do(http.MethodGet, "/me", tok); res.Status != http.StatusUnauthorized {
		t.Fatalf("session outlived max_lifetime: %+v", res)
	}
}

func TestCrossOriginUnsafeRequestsAreRejected(t *testing.T) {
	e := setup(t, tegeltest.WithEnv("TEGEL_SESSION_CSRF_TRUSTED_ORIGINS=https://admin.example.com"))
	cases := []struct {
		method, site, origin string
		want                 int
	}{
		{http.MethodPost, "cross-site", "", http.StatusForbidden},
		{http.MethodPost, "same-origin", "", http.StatusNoContent},
		{http.MethodPost, "", "", http.StatusNoContent}, // non-browser client
		{http.MethodPost, "cross-site", "https://admin.example.com", http.StatusNoContent},
		{http.MethodGet, "cross-site", "", http.StatusUnauthorized},
	}
	for _, c := range cases {
		path := "/login/x"
		if c.method == http.MethodGet {
			path = "/me"
		}
		req := e.srv.NewRequest(c.method, path, nil)
		if c.site != "" {
			req.Header.Set("Sec-Fetch-Site", c.site)
		}
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		res := e.srv.Do(req)
		if res.Status != c.want {
			t.Errorf("%+v: status %d", c, res.Status)
		}
		if c.want == http.StatusForbidden && res.Header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("403 must be a problem: %v", res.Header)
		}
	}
}

func TestCSRFCanBeDisabled(t *testing.T) {
	e := setup(t, tegeltest.WithEnv("TEGEL_SESSION_CSRF_ENABLED=false"))
	req := e.srv.NewRequest(http.MethodPost, "/login/x", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if res := e.srv.Do(req); res.Status != http.StatusNoContent {
		t.Fatalf("status %d", res.Status)
	}
}

func TestCSRFBypassForTokenEndpoints(t *testing.T) {
	app := tegeltest.New(t)
	session.New(app, session.WithStore(session.NewMemoryStore()), session.WithCSRFBypass("POST /login/bypass"))
	routes(app)
	srv := tegeltest.Start(t, app)
	for path, want := range map[string]int{"/login/bypass": http.StatusNoContent, "/login/other": http.StatusForbidden} {
		req := srv.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		if res := srv.Do(req); res.Status != want {
			t.Errorf("%s: %d, want %d", path, res.Status, want)
		}
	}
}

func TestCSRFBypassFromConfig(t *testing.T) {
	e := setup(t, tegeltest.WithEnv("TEGEL_SESSION_CSRF_BYPASS=/login/bypass"))
	req := e.srv.NewRequest(http.MethodPost, "/login/bypass", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if res := e.srv.Do(req); res.Status != http.StatusNoContent {
		t.Fatalf("status %d", res.Status)
	}
}

func TestInsecureCookieForLocalHTTP(t *testing.T) {
	e := setup(t, tegeltest.WithEnv("TEGEL_SESSION_COOKIE_SECURE=false", "TEGEL_SESSION_COOKIE_NAME=sid"))
	res := e.srv.Do(e.srv.NewRequest(http.MethodPost, "/login/anna", nil))
	c := (&http.Response{Header: res.Header}).Cookies()
	if len(c) != 1 || c[0].Name != "sid" || c[0].Secure {
		t.Fatalf("cookies %+v", c)
	}
}

func TestInvalidConfigIsReported(t *testing.T) {
	for env, want := range map[string]string{
		"TEGEL_SESSION_COOKIE_SECURE=false":    "__Host-",
		"TEGEL_SESSION_COOKIE_SAME_SITE=loose": "same_site",
		"TEGEL_SESSION_IDLE_TIMEOUT=0s":        "idle_timeout",
		"TEGEL_SESSION_MAX_LIFETIME=1m":        "max_lifetime",
		"TEGEL_SESSION_CSRF_TRUSTED_ORIGINS=x": "trusted_origins",
		"TEGEL_SESSION_CSRF_BYPASS=GET":        "bypass",
	} {
		app := tegeltest.New(t, tegeltest.WithEnv(env))
		session.New(app)
		if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v", env, err)
		}
	}
}

func TestCleanupRemovesExpiredSessions(t *testing.T) {
	c := &clock{now: time.Now()}
	store := session.NewMemoryStore()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_SESSION_CLEANUP_INTERVAL=10ms"))
	session.New(app, session.WithStore(store), session.WithClock(c.Now))
	ctx := context.Background()
	_ = store.Save(ctx, "old", session.Record{Data: []byte("{}"), Expires: c.Now().Add(-time.Minute)})
	_ = store.Save(ctx, "new", session.Record{Data: []byte("{}"), Expires: c.Now().Add(time.Hour)})
	tegeltest.Start(t, app)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok, _ := store.Load(ctx, "old"); !ok {
			if _, ok, _ := store.Load(ctx, "new"); !ok {
				t.Fatal("cleanup removed a live session")
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("expired session not cleaned up")
}

func TestFromWithoutMiddlewareIsAnEmptyDetachedSession(t *testing.T) {
	s := session.From(context.Background())
	if !s.Detached() {
		t.Fatal("a session from outside the middleware isn't detached")
	}
	if err := s.Set("k", 1); err != nil {
		t.Fatal(err)
	}
	if v, ok := session.Get[int](s, "k"); !ok || v != 1 {
		t.Fatalf("got %v %v", v, ok)
	}
}

// A request that loaded the session before a logout must not write it
// back afterwards: the logout stays.
func TestSlowRequestCannotUndoLogout(t *testing.T) {
	app := tegeltest.New(t)
	sm := session.New(app)
	entered, release := make(chan struct{}), make(chan struct{})
	app.Routes(func(r chi.Router) {
		r.Post("/login/{user}", func(w http.ResponseWriter, r *http.Request) {
			s := session.From(r.Context())
			s.Renew()
			s.SetOwner(chi.URLParam(r, "user"))
			w.WriteHeader(http.StatusNoContent)
		})
		r.Get("/me", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(session.From(r.Context()).Owner()))
		})
		r.Post("/slow", func(w http.ResponseWriter, r *http.Request) {
			s := session.From(r.Context())
			_ = s.Owner()
			close(entered)
			<-release
			_ = s.Set("seen", true)
			w.WriteHeader(http.StatusNoContent)
		})
		r.Post("/logout-all", func(w http.ResponseWriter, r *http.Request) {
			if _, err := sm.DestroyOwner(r.Context(), "anna", nil); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
		})
	})
	e := &env{srv: tegeltest.Start(t, app)}
	_, c := e.do(http.MethodPost, "/login/anna", "")
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.do(http.MethodPost, "/slow", c.Value)
	}()
	<-entered
	if res, _ := e.do(http.MethodPost, "/logout-all", ""); res.Status != http.StatusOK {
		t.Fatalf("logout: %+v", res)
	}
	close(release)
	<-done
	if res, _ := e.do(http.MethodGet, "/me", c.Value); res.Body != "" {
		t.Fatalf("logged-out session came back as %q", res.Body)
	}
}

// A request that loaded the session before a parallel login renewed it
// must not expire the cookie: the browser now holds the new token.
func TestSlowRequestKeepsCookieRenewedMeanwhile(t *testing.T) {
	c := &clock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	app := tegeltest.New(t)
	session.New(app, session.WithClock(c.Now))
	routes(app)
	entered, release := make(chan struct{}), make(chan struct{})
	app.Routes(func(r chi.Router) {
		r.Get("/slow", func(_ http.ResponseWriter, r *http.Request) {
			_, _ = session.Get[string](session.From(r.Context()), "user")
			close(entered)
			<-release
		})
	})
	e := &env{srv: tegeltest.Start(t, app)}
	old := e.login(t)
	c.Add(2 * time.Minute) // past the touch interval, so the read-only request writes
	var slow *http.Cookie
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, slow = e.do(http.MethodGet, "/slow", old)
	}()
	<-entered
	if _, renewed := e.do(http.MethodPost, "/login/bob", old); renewed == nil || renewed.Value == old {
		t.Fatalf("login did not renew: %v", renewed)
	}
	close(release)
	<-done
	if slow != nil {
		t.Fatalf("slow request set cookie %v", slow)
	}
}

// A long request, such as an event stream, sees what has happened to its
// session since it started, without keeping the session alive.
func TestStoredReadsTheSessionAgain(t *testing.T) {
	clk := &clock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	store := &recordingStore{Store: session.NewMemoryStore()}
	app := tegeltest.New(t)
	session.New(app, session.WithStore(store), session.WithClock(clk.Now), session.WithIdleTimeout(time.Hour))
	routes(app)
	var during func(ctx context.Context)
	app.Routes(func(r chi.Router) {
		r.Get("/long", func(_ http.ResponseWriter, r *http.Request) { during(r.Context()) })
	})
	e := &env{srv: tegeltest.Start(t, app), clock: clk, store: store}
	cookie := e.login(t)
	ran := false
	during = func(ctx context.Context) {
		ran = true
		user := func() string {
			s, err := session.From(ctx).Stored(ctx)
			if err != nil {
				t.Error(err)
			}
			v, _ := session.Get[string](s, "user")
			return v
		}
		if got := user(); got != "anna" {
			t.Errorf("user %q", got)
		}
		saves := store.saves()
		clk.Add(30 * time.Minute)
		if user() != "anna" || store.saves() != saves {
			t.Error("reading it again should only read")
		}
		clk.Add(31 * time.Minute)
		if got := user(); got != "" {
			t.Errorf("expired, but has %q", got)
		}
		clk.Add(-31 * time.Minute)
		e.do(http.MethodPost, "/logout", cookie) //nolint:contextcheck // another request, on its own
		if got := user(); got != "" {
			t.Errorf("destroyed, but has %q", got)
		}
	}
	e.do(http.MethodGet, "/long", cookie)
	if !ran {
		t.Fatal("not run")
	}
	if s, err := session.From(t.Context()).Stored(t.Context()); err != nil || !s.Detached() {
		t.Errorf("outside the middleware: %v", err)
	}
}
