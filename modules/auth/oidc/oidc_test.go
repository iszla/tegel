package oidc_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	jose "github.com/go-jose/go-jose/v4"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/oidc"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/tegeltest"
)

func whoami(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.From(r.Context())
	_, _ = w.Write([]byte(p.Name + " via " + p.Scheme + " roles=" + strings.Join(p.Roles, ",") + " email=" + p.Attrs["email"]))
}

type app struct {
	srv *tegeltest.Server
	idp *idp
	jar map[string]string
}

func setup(t *testing.T, env ...string) *app {
	t.Helper()
	return setupWith(t, newIDP(t), env...)
}

func setupWith(t *testing.T, p *idp, env ...string) *app {
	t.Helper()
	a := tegeltest.New(t, tegeltest.WithEnv(append([]string{
		"TEGEL_OIDC_ISSUER=" + p.URL,
		"TEGEL_OIDC_CLIENT_ID=shop",
		"TEGEL_OIDC_CLIENT_SECRET=s3cret",
		"TEGEL_OIDC_AUDIENCE=shop-api",
		"TEGEL_OIDC_ROLES_CLAIM=realm_access.roles",
	}, env...)...))
	sm := session.New(a)
	o := oidc.New(a, oidc.WithSession(sm))
	au := auth.New(a, auth.Session(sm), o.Bearer())
	a.Routes(func(r chi.Router) {
		r.With(au.Require()).Get("/me", whoami)
		r.With(au.Require(auth.Roles("admin"))).Get("/admin", whoami)
	})
	return &app{srv: tegeltest.Start(t, a), idp: p, jar: map[string]string{}}
}

var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// do sends a request without following redirects, carrying the app's
// cookies (set manually: they are Secure and the test server is plain HTTP).
type response struct {
	StatusCode int
	Header     http.Header
}

func (a *app) do(t *testing.T, method, target string, header ...string) (response, string) {
	t.Helper()
	if strings.HasPrefix(target, "/") {
		target = a.srv.URL + target
	}
	req, _ := http.NewRequestWithContext(context.Background(), method, target, nil)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	if strings.HasPrefix(target, a.srv.URL) {
		for k, v := range a.jar {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, _ := io.ReadAll(res.Body)
	if strings.HasPrefix(target, a.srv.URL) {
		for _, c := range res.Cookies() {
			if c.MaxAge < 0 {
				delete(a.jar, c.Name)
			} else {
				a.jar[c.Name] = c.Value
			}
		}
	}
	return response{StatusCode: res.StatusCode, Header: res.Header}, string(body)
}

// login runs the whole browser flow and returns where the app sent the
// user afterwards.
func (a *app) login(t *testing.T, loginPath string) string {
	t.Helper()
	res, _ := a.do(t, http.MethodGet, loginPath)
	if res.StatusCode != http.StatusFound || !strings.HasPrefix(res.Header.Get("Location"), a.idp.URL+"/authorize?") {
		t.Fatalf("login: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	res, body := a.do(t, http.MethodGet, res.Header.Get("Location"))
	if res.StatusCode != http.StatusFound {
		t.Fatalf("authorize: %d %s", res.StatusCode, body)
	}
	cb := res.Header.Get("Location")
	if !strings.HasPrefix(cb, a.srv.URL+"/auth/callback?") {
		t.Fatalf("callback url %s", cb)
	}
	res, body = a.do(t, http.MethodGet, cb)
	if res.StatusCode != http.StatusFound {
		t.Fatalf("callback: %d %s", res.StatusCode, body)
	}
	return res.Header.Get("Location")
}

func TestBrowserLoginFlow(t *testing.T) {
	a := setup(t)
	if res, _ := a.do(t, http.MethodGet, "/me"); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", res.StatusCode)
	}
	if dest := a.login(t, "/auth/login?return_to=/orders/7"); dest != "/orders/7" {
		t.Fatalf("redirected to %q", dest)
	}
	res, body := a.do(t, http.MethodGet, "/admin")
	if res.StatusCode != http.StatusOK || body != "Anna Andersson via session roles=admin email=anna@example.com" {
		t.Fatalf("admin: %d %s", res.StatusCode, body)
	}
	got := a.idp.lastToken
	if got.Get("code_verifier") == "" || got.Get("grant_type") != "authorization_code" {
		t.Fatalf("token request %v", got)
	}
}

// Each cookieless hit on the login route stores a session for the flow;
// it must not live for the full idle timeout, or a loop of anonymous
// requests fills the store for a week. Logging in gives the usual lifetime.
func TestLoginAttemptSessionsAreShortLived(t *testing.T) {
	a := setup(t)
	res, _ := a.do(t, http.MethodGet, "/auth/login")
	var flow *http.Cookie
	for _, c := range (&http.Response{Header: res.Header}).Cookies() {
		flow = c
	}
	if flow == nil || flow.MaxAge <= 0 || flow.MaxAge > 600 {
		t.Fatalf("login attempt cookie %+v", flow)
	}
	a.jar = map[string]string{}
	a.login(t, "/auth/login")
	if res, _ := a.do(t, http.MethodGet, "/me"); res.StatusCode != http.StatusOK {
		t.Fatalf("after login: %d", res.StatusCode)
	}
}

func TestReturnToMustBeLocal(t *testing.T) {
	for _, evil := range []string{
		"https://evil.example", "//evil.example", "/\\evil.example", "/\t/evil.example", "/\n/evil.example", " //evil.example",
		// http.Redirect cleans the path, so these would become "/\evil.example".
		"/./\\evil.example", "/a/../\\evil.example/x", "/ok\\path",
	} {
		a := setup(t)
		if dest := a.login(t, "/auth/login?return_to="+url.QueryEscape(evil)); dest != "/" {
			t.Errorf("%s: redirected to %q", evil, dest)
		}
	}
}

func TestCallbackRejectsForgedState(t *testing.T) {
	a := setup(t)
	a.do(t, http.MethodGet, "/auth/login")
	res, body := a.do(t, http.MethodGet, "/auth/callback?code=code-1&state=forged")
	if res.StatusCode != http.StatusBadRequest || res.Header.Get("Content-Type") != "application/problem+json" {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
	if res, _ := a.do(t, http.MethodGet, "/auth/callback?code=code-1&state=x"); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("callback without a flow: %d", res.StatusCode)
	}
}

func TestCallbackReportsProviderErrors(t *testing.T) {
	a := setup(t)
	a.do(t, http.MethodGet, "/auth/login")
	res, body := a.do(t, http.MethodGet, "/auth/callback?error=access_denied&error_description=nope&state=x")
	if res.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "access_denied") {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
}

func TestLogoutEndsBothSessions(t *testing.T) {
	a := setup(t, "TEGEL_OIDC_POST_LOGOUT_REDIRECT_URL=https://shop.example/bye")
	a.login(t, "/auth/login")
	res, _ := a.do(t, http.MethodPost, "/auth/logout")
	loc, _ := url.Parse(res.Header.Get("Location"))
	if res.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc.String(), a.idp.URL+"/logout?") {
		t.Fatalf("logout: %d %s", res.StatusCode, loc)
	}
	if loc.Query().Get("id_token_hint") == "" || loc.Query().Get("post_logout_redirect_uri") != "https://shop.example/bye" || loc.Query().Get("client_id") != "shop" {
		t.Fatalf("logout query %v", loc.Query())
	}
	if res, _ := a.do(t, http.MethodGet, "/me"); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("still logged in: %d", res.StatusCode)
	}
}

func TestBearerJWT(t *testing.T) {
	a := setup(t)
	call := func(token string) (int, string) {
		res, body := a.do(t, http.MethodGet, "/me", "Authorization", "Bearer "+token)
		return res.StatusCode, body
	}
	good := a.idp.sign(map[string]any{"aud": "shop-api", "sub": "svc-1", "preferred_username": "billing", "realm_access": map[string]any{"roles": []string{"admin"}}})
	if status, body := call(good); status != 200 || body != "billing via oidc roles=admin email=" {
		t.Fatalf("good: %d %s", status, body)
	}
	if status, _ := call(a.idp.sign(map[string]any{"aud": "other", "sub": "x"})); status != http.StatusUnauthorized {
		t.Fatalf("wrong audience: %d", status)
	}
	if status, _ := call(a.idp.sign(map[string]any{"aud": "shop-api", "sub": "x", "exp": time.Now().Add(-time.Minute).Unix()})); status != http.StatusUnauthorized {
		t.Fatalf("expired: %d", status)
	}
	if status, _ := call("tok_not-a-jwt"); status != http.StatusUnauthorized {
		t.Fatalf("opaque token: %d", status)
	}
}

// countJWKS counts the IdP's JWKS requests and fails them while down is set.
func countJWKS(p *idp) (fetches *atomic.Int32, down *atomic.Bool) {
	fetches, down = new(atomic.Int32), new(atomic.Bool)
	h := p.Config.Handler
	p.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/jwks" {
			fetches.Add(1)
			if down.Load() {
				http.Error(w, "down", http.StatusBadGateway)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
	return fetches, down
}

func TestBearerReusesCachedKeys(t *testing.T) {
	for _, algs := range []string{"", "RS256"} {
		p := newIDP(t)
		fetches, _ := countJWKS(p)
		a := setupWith(t, p, "TEGEL_OIDC_SIGNING_ALGS="+algs)
		good := p.sign(map[string]any{"aud": "shop-api", "sub": "svc-1"})
		for range 20 {
			if res, body := a.do(t, http.MethodGet, "/me", "Authorization", "Bearer "+good); res.StatusCode != http.StatusOK {
				t.Fatalf("signing_algs=%q: %d %s", algs, res.StatusCode, body)
			}
		}
		// Tokens with unknown key IDs don't make every request refetch.
		bad := strings.Split(good, ".")
		bad[0] = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"nope","typ":"JWT"}`))
		for range 5 {
			a.do(t, http.MethodGet, "/me", "Authorization", "Bearer "+strings.Join(bad, "."))
		}
		if n := fetches.Load(); n > 2 {
			t.Errorf("signing_algs=%q: JWKS fetched %d times", algs, n)
		}
	}
}

// A JWKS outage is the provider's problem, not the client's: 503, not 401.
func TestBearerKeyFetchFailureIsUnavailable(t *testing.T) {
	p := newIDP(t)
	_, down := countJWKS(p)
	down.Store(true)
	a := setupWith(t, p)
	good := p.sign(map[string]any{"aud": "shop-api", "sub": "svc-1"})
	if res, _ := a.do(t, http.MethodGet, "/me", "Authorization", "Bearer "+good); res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("JWKS down: %d", res.StatusCode)
	}
}

// An ID token proves a login to the client; it is not an access token.
// Even when its aud matches (audience defaults to client_id), it isn't
// accepted as a bearer token.
func TestIDTokensAreNotBearerTokens(t *testing.T) {
	a := setup(t, "TEGEL_OIDC_AUDIENCE=shop")
	call := func(claims map[string]any) int {
		res, _ := a.do(t, http.MethodGet, "/me", "Authorization", "Bearer "+a.idp.sign(claims))
		return res.StatusCode
	}
	if status := call(map[string]any{"aud": "shop", "sub": "u-1"}); status != http.StatusOK {
		t.Fatalf("access token: %d", status)
	}
	for name, claims := range map[string]map[string]any{
		"nonce":       {"aud": "shop", "sub": "u-1", "nonce": "n-1"},
		"at_hash":     {"aud": "shop", "sub": "u-1", "at_hash": "x"},
		"c_hash":      {"aud": "shop", "sub": "u-1", "c_hash": "x"},
		"keycloak ID": {"aud": "shop", "sub": "u-1", "typ": "ID"},
	} {
		if status := call(claims); status != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, status)
		}
	}
}

// A provider that advertises ML-DSA-65 works without configuration: tegel
// verifies it itself, though go-oidc doesn't know it. signing_algs still
// narrows what is accepted.
func TestSigningAlgs(t *testing.T) {
	p := newIDP(t, jose.MLDSA65)
	p.advertise("ES256", "RS256", "ML-DSA-65") // as grind does
	a := setupWith(t, p)
	if dest := a.login(t, "/auth/login?return_to=/me"); dest != "/me" {
		t.Fatalf("login with an advertised ML-DSA-65: %q", dest)
	}
	good := p.sign(map[string]any{"aud": "shop-api", "sub": "svc-1", "preferred_username": "billing"})
	if res, body := a.do(t, http.MethodGet, "/me", "Authorization", "Bearer "+good); res.StatusCode != http.StatusOK {
		t.Fatalf("bearer: %d %s", res.StatusCode, body)
	}

	narrow := setupWith(t, p, "TEGEL_OIDC_SIGNING_ALGS=RS256")
	res, _ := narrow.do(t, http.MethodGet, "/auth/login")
	res, _ = narrow.do(t, http.MethodGet, res.Header.Get("Location"))
	if res, _ = narrow.do(t, http.MethodGet, res.Header.Get("Location")); res.StatusCode == http.StatusFound {
		t.Fatal("ML-DSA accepted though signing_algs is RS256")
	}
}

// A provider that starts using an algorithm after the app read its metadata
// (grind lists ML-DSA-65 once an app is set to it) is asked again, at most
// every 10 seconds, instead of refusing every login until a restart.
func TestProviderStartsAdvertisingAlg(t *testing.T) {
	p := newIDP(t, jose.MLDSA65)
	p.advertise("ES256", "RS256")
	a := setupWith(t, p)
	// Discovery runs at start, with the old list.
	if res, _ := a.do(t, http.MethodGet, "/me"); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("me: %d", res.StatusCode)
	}
	p.advertise("ES256", "RS256", "ML-DSA-65")
	if dest := a.login(t, "/auth/login?return_to=/me"); dest != "/me" {
		t.Fatalf("login after the provider added ML-DSA-65: %q", dest)
	}
	p.mu.Lock()
	n := p.discoveries
	p.mu.Unlock()
	// A token in an algorithm the provider doesn't list doesn't make every
	// request ask again.
	bad := p.sign(map[string]any{"aud": "shop-api", "sub": "svc-1"})
	p.advertise("ES256", "RS256")
	for range 3 {
		a.do(t, http.MethodGet, "/me", "Authorization", "Bearer "+bad)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.discoveries > n+1 {
		t.Errorf("%d discoveries for 3 requests", p.discoveries-n)
	}
}

// While the provider hangs, requests answer 503 at once instead of each
// queueing for its own discovery attempt; discovery is retried later.
func TestHangingProviderAnswersUnavailableAtOnce(t *testing.T) {
	p := newIDP(t)
	var discoveries atomic.Int32
	var down atomic.Bool
	down.Store(true)
	h := p.Config.Handler
	p.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/openid-configuration" {
			discoveries.Add(1)
			if down.Load() {
				<-r.Context().Done()
				return
			}
		}
		h.ServeHTTP(w, r)
	})
	var skew atomic.Int64
	clock := func() time.Time { return time.Now().Add(time.Duration(skew.Load())) }
	a := tegeltest.New(t, tegeltest.WithEnv("TEGEL_OIDC_ISSUER="+p.URL, "TEGEL_OIDC_AUDIENCE=shop-api"))
	o := oidc.New(a, oidc.WithHTTPClient(&http.Client{Timeout: 200 * time.Millisecond}), oidc.WithClock(clock))
	au := auth.New(a, o.Bearer())
	a.Routes(func(r chi.Router) { r.With(au.Require()).Get("/me", whoami) })
	srv := tegeltest.Start(t, a)
	me := func() int {
		req := srv.NewRequest(http.MethodGet, "/me", nil)
		req.Header.Set("Authorization", "Bearer "+p.sign(map[string]any{"aud": "shop-api", "sub": "svc-1"}))
		return srv.Do(req).Status
	}

	burst := func() time.Duration {
		began := time.Now()
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() {
				if s := me(); s != http.StatusServiceUnavailable {
					t.Errorf("provider down: %d", s)
				}
			})
		}
		wg.Wait()
		return time.Since(began)
	}
	if took := burst(); took > 500*time.Millisecond {
		t.Errorf("5 requests after a failed discovery took %v", took)
	}
	if n := discoveries.Load(); n != 1 {
		t.Errorf("%d discovery attempts, want only the one at start", n)
	}
	// Once the failure is old, one request retries and the rest share it.
	skew.Store(int64(time.Minute))
	if took := burst(); took > 800*time.Millisecond {
		t.Errorf("5 requests sharing one discovery attempt took %v", took)
	}
	if n := discoveries.Load(); n != 2 {
		t.Errorf("%d discovery attempts, want 2", n)
	}

	down.Store(false)
	skew.Store(int64(2 * time.Minute))
	if s := me(); s != http.StatusOK {
		t.Fatalf("provider back: %d", s)
	}
}

func TestUnreachableIssuerDoesNotBlockStartup(t *testing.T) {
	a := tegeltest.New(t, tegeltest.WithEnv("TEGEL_OIDC_ISSUER=http://127.0.0.1:1", "TEGEL_OIDC_AUDIENCE=api"))
	o := oidc.New(a)
	au := auth.New(a, o.Bearer())
	a.Routes(func(r chi.Router) { r.With(au.Require()).Get("/me", whoami) })
	srv := tegeltest.Start(t, a)
	req := srv.NewRequest(http.MethodGet, "/me", nil)
	req.Header.Set("Authorization", "Bearer a.b.c")
	if res := srv.Do(req); res.Status != http.StatusServiceUnavailable {
		t.Fatalf("status %d", res.Status)
	}
}

// lockedBuffer collects log output written from several goroutines.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Browsers don't send a SameSite=Strict cookie on the redirect back from a
// provider on another site, so the callback finds no login attempt.
func TestStrictSessionCookieIsWarnedAbout(t *testing.T) {
	for sameSite, warned := range map[string]bool{"strict": true, "lax": false} {
		var logs lockedBuffer
		a := tegeltest.New(t, tegeltest.WithEnv("TEGEL_OIDC_ISSUER=http://127.0.0.1:1", "TEGEL_OIDC_CLIENT_ID=shop", "TEGEL_SESSION_COOKIE_SAME_SITE="+sameSite),
			tegeltest.WithCoreOptions(core.WithStdout(&logs), core.WithStderr(&logs)))
		oidc.New(a, oidc.WithSession(session.New(a)))
		tegeltest.Start(t, a)
		if got := strings.Contains(logs.String(), "same_site"); got != warned {
			t.Errorf("same_site %s: warned %v, want %v\n%s", sameSite, got, warned, logs.String())
		}
	}
}

func TestConfigValidation(t *testing.T) {
	cases := map[string][]string{
		"issuer":    {"TEGEL_OIDC_CLIENT_ID=x"},
		"client_id": {"TEGEL_OIDC_ISSUER=https://idp.example"},
	}
	for want, env := range cases {
		a := tegeltest.New(t, tegeltest.WithEnv(env...))
		oidc.New(a, oidc.WithSession(session.New(a)))
		if err := a.Start(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: err = %v", env, err)
		}
	}
	// Bearer-only needs an audience instead of a client.
	a := tegeltest.New(t, tegeltest.WithEnv("TEGEL_OIDC_ISSUER=https://idp.example"))
	oidc.New(a)
	if err := a.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "audience") {
		t.Errorf("bearer-only: err = %v", err)
	}
}
