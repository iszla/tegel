package oidc_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/oidc"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/tegeltest"
)

// callback runs the browser flow up to and including the callback.
func (a *app) callback(t *testing.T) (response, string) {
	t.Helper()
	res, _ := a.do(t, http.MethodGet, "/auth/login")
	res, _ = a.do(t, http.MethodGet, res.Header.Get("Location"))
	return a.do(t, http.MethodGet, res.Header.Get("Location"))
}

func TestAllowedDomains(t *testing.T) {
	const two = "TEGEL_OIDC_ALLOWED_DOMAINS=acme.com,Acme.se"
	type claims = map[string]any
	anna := func(more claims) claims {
		more["email"] = "anna@acme.com"
		return more
	}
	for name, c := range map[string]struct {
		provider string
		claims   claims
		ok       bool
	}{
		"google: in the domain":        {"google", claims{"hd": "acme.com"}, true},
		"google: another allowed one":  {"google", claims{"hd": "ACME.SE"}, true},
		"google: another organisation": {"google", claims{"hd": "evil.example"}, false},
		"google: a subdomain":          {"google", claims{"hd": "x.acme.com"}, false},
		// Personal accounts can have any address, also one from an old job.
		"google: only the email matches": {"google", anna(claims{"email_verified": true}), false},
		"google: not a string":           {"google", claims{"hd": []string{"acme.com"}}, false},
		"google: empty":                  {"google", claims{"hd": ""}, false},

		"standard: verified":             {"standard", anna(claims{"email_verified": true}), true},
		"standard: another allowed one":  {"standard", claims{"email": "a@ACME.se", "email_verified": true}, true},
		"standard: verified as a string": {"standard", anna(claims{"email_verified": "true"}), true},
		"standard: the default":          {"", anna(claims{"email_verified": true}), true},
		"standard: not verified":         {"standard", anna(claims{"email_verified": false}), false},
		"standard: not said":             {"standard", anna(claims{}), false},
		"standard: another domain":       {"standard", claims{"email": "a@evil.example", "email_verified": true}, false},
		"standard: a subdomain":          {"standard", claims{"email": "a@x.acme.com", "email_verified": true}, false},
		"standard: two at signs":         {"standard", claims{"email": "a@acme.com@evil.example", "email_verified": true}, false},
		"standard: no at sign":           {"standard", claims{"email": "acme.com", "email_verified": true}, false},
		"standard: no email":             {"standard", claims{"email": nil, "email_verified": true}, false},
		"standard: others' claims":       {"standard", anna(claims{"hd": "acme.com", "xms_edov": true}), false},

		"microsoft: verified": {"microsoft", anna(claims{"xms_edov": true}), true},
		// Seen in real tokens instead of the documented boolean.
		"microsoft: verified as a string":  {"microsoft", anna(claims{"xms_edov": "1"}), true},
		"microsoft: verified as a number":  {"microsoft", anna(claims{"xms_edov": 1}), true},
		"microsoft: not verified":          {"microsoft", anna(claims{"xms_edov": false}), false},
		"microsoft: not verified, as text": {"microsoft", anna(claims{"xms_edov": "0"}), false},
		// Any Entra admin can give a user any email address.
		"microsoft: claim not set up": {"microsoft", anna(claims{"email_verified": true}), false},
		"microsoft: another domain":   {"microsoft", claims{"email": "a@evil.example", "xms_edov": true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			env := []string{two}
			if c.provider != "" {
				env = append(env, "TEGEL_OIDC_PROVIDER="+c.provider)
			}
			a := setup(t, env...)
			a.idp.claims = c.claims
			login, me := http.StatusFound, http.StatusOK
			if !c.ok {
				login, me = http.StatusForbidden, http.StatusUnauthorized
			}
			res, body := a.callback(t)
			if res.StatusCode != login {
				t.Fatalf("callback: %d %s", res.StatusCode, body)
			}
			if !c.ok && (res.Header.Get("Content-Type") != "application/problem+json" || strings.Contains(strings.ToLower(body), "acme")) {
				t.Errorf("%s %s", res.Header.Get("Content-Type"), body)
			}
			if res, _ := a.do(t, http.MethodGet, "/me"); res.StatusCode != me {
				t.Errorf("/me: %d, want %d", res.StatusCode, me)
			}
		})
	}
}

func TestWithoutAllowedDomainsEverybodyMayComeIn(t *testing.T) {
	a := setup(t, "TEGEL_OIDC_PROVIDER=google")
	a.idp.claims = map[string]any{"hd": "evil.example"}
	a.login(t, "/auth/login")
}

// atIDP sends every request to the test provider, whatever its host.
type atIDP struct{ idp *idp }

func (c atIDP) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	to, err := url.Parse(c.idp.URL)
	if err != nil {
		return nil, err
	}
	r.URL.Scheme, r.URL.Host, r.Host = to.Scheme, to.Host, to.Host
	if i := strings.Index(r.URL.Path, "/.well-known/"); i > 0 {
		r.URL.Path = r.URL.Path[i:]
	}
	return http.DefaultTransport.RoundTrip(r)
}

// Google and Microsoft are recognised, so that forgetting to name them
// doesn't make tegel trust their email addresses.
func TestProviderIsRecognisedByItsIssuer(t *testing.T) {
	const tenant = "https://login.microsoftonline.com/8b87af7d-8647-4dc7-8df4-5f69a2011bb5/v2.0"
	for name, c := range map[string]struct {
		issuer, provider string
		ok               map[string]any
	}{
		"google":     {"https://accounts.google.com", "", map[string]any{"hd": "acme.com"}},
		"microsoft":  {tenant, "", map[string]any{"xms_edov": true}},
		"overridden": {tenant, "standard", map[string]any{"email_verified": true}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newIDP(t)
			p.issuer = c.issuer
			env := []string{"TEGEL_OIDC_ISSUER=" + c.issuer, "TEGEL_OIDC_AUDIENCE=shop-api", "TEGEL_OIDC_ALLOWED_DOMAINS=acme.com"}
			if c.provider != "" {
				env = append(env, "TEGEL_OIDC_PROVIDER="+c.provider)
			}
			a := tegeltest.New(t, tegeltest.WithEnv(env...))
			o := oidc.New(a, oidc.WithHTTPClient(&http.Client{Transport: atIDP{p}}))
			au := auth.New(a, o.Bearer())
			a.Routes(func(r chi.Router) { r.With(au.Require()).Get("/me", whoami) })
			srv := &app{srv: tegeltest.Start(t, a), idp: p}
			for _, claim := range []string{"hd", "xms_edov", "email_verified"} {
				claims := map[string]any{"iss": c.issuer, "aud": "shop-api", "sub": "u-1", "email": "anna@acme.com"}
				want := http.StatusUnauthorized
				if v, ok := c.ok[claim]; ok {
					claims[claim], want = v, http.StatusOK
				} else if claim == "hd" {
					claims[claim] = "acme.com"
				} else {
					claims[claim] = true
				}
				if res, body := srv.do(t, http.MethodGet, "/me", "Authorization", "Bearer "+p.sign(claims)); res.StatusCode != want {
					t.Errorf("%s: %d %s, want %d", claim, res.StatusCode, body, want)
				}
			}
		})
	}
}

func TestAllowedDomainsApplyToBearerTokens(t *testing.T) {
	a := setup(t, "TEGEL_OIDC_PROVIDER=google", "TEGEL_OIDC_ALLOWED_DOMAINS=acme.com")
	for hd, want := range map[string]int{"acme.com": http.StatusOK, "evil.example": http.StatusUnauthorized, "": http.StatusUnauthorized} {
		tok := a.idp.sign(map[string]any{"aud": "shop-api", "sub": "u-1", "hd": hd})
		if res, body := a.do(t, http.MethodGet, "/me", "Authorization", "Bearer "+tok); res.StatusCode != want {
			t.Errorf("%q: %d %s", hd, res.StatusCode, body)
		}
	}
}

// Without the hint, a browser signed in to one personal Google account is
// sent straight back with it, and refused, each time.
func TestAllowedDomainsAreHintedToTheProvider(t *testing.T) {
	for _, c := range []struct{ provider, domains, want string }{
		{"google", "acme.com", "acme.com"},
		{"google", "acme.com,acme.se", "*"},
		{"google", "", ""},
		{"standard", "acme.com", ""},
		{"microsoft", "acme.com", ""},
	} {
		env := []string{"TEGEL_OIDC_PROVIDER=" + c.provider}
		if c.domains != "" {
			env = append(env, "TEGEL_OIDC_ALLOWED_DOMAINS="+c.domains)
		}
		a := setup(t, env...)
		res, _ := a.do(t, http.MethodGet, "/auth/login")
		u, err := url.Parse(res.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if q := u.Query(); q.Get("hd") != c.want || q.Has("hd") != (c.want != "") {
			t.Errorf("%+v: %s", c, u.RawQuery)
		}
	}
}

func TestProviderIsValidated(t *testing.T) {
	const ms = "https://login.microsoftonline.com/"
	for _, c := range []struct{ issuer, provider, want string }{
		{"http://127.0.0.1:1", "gogle", "provider"},
		// One issuer for every organisation: discovery can't succeed.
		{ms + "common/v2.0", "", "tenant"},
		{ms + "organizations/v2.0", "microsoft", "tenant"},
		{ms + "consumers/v2.0", "", "tenant"},
	} {
		app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_OIDC_ISSUER="+c.issuer, "TEGEL_OIDC_CLIENT_ID=shop", "TEGEL_OIDC_PROVIDER="+c.provider))
		oidc.New(app, oidc.WithSession(session.New(app)))
		if err := app.Start(t.Context()); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestAllowedDomainsAreValidated(t *testing.T) {
	for _, bad := range []string{"*", "@acme.com", "anna@acme.com", "https://acme.com", "*.acme.com", "acme"} {
		app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_OIDC_ISSUER=http://127.0.0.1:1", "TEGEL_OIDC_CLIENT_ID=shop", "TEGEL_OIDC_ALLOWED_DOMAINS="+bad))
		oidc.New(app, oidc.WithSession(session.New(app)))
		if err := app.Start(t.Context()); err == nil || !strings.Contains(err.Error(), "allowed_domains") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
