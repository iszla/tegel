package oidc_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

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
	for name, c := range map[string]struct {
		env    string
		claims map[string]any
		want   int
	}{
		"in the domain":        {two, map[string]any{"hd": "acme.com"}, http.StatusFound},
		"another allowed one":  {two, map[string]any{"hd": "ACME.SE"}, http.StatusFound},
		"another organisation": {two, map[string]any{"hd": "evil.example"}, http.StatusForbidden},
		"a subdomain":          {two, map[string]any{"hd": "x.acme.com"}, http.StatusForbidden},
		// Anyone can make a personal account with any email address.
		"only the email matches": {two, map[string]any{"email": "eve@acme.com", "email_verified": true}, http.StatusForbidden},
		"not a string":           {two, map[string]any{"hd": []string{"acme.com"}}, http.StatusForbidden},
		"empty claim":            {two, map[string]any{"hd": ""}, http.StatusForbidden},
		"no setting":             {"TEGEL_OIDC_CLIENT_ID=shop", map[string]any{"hd": "evil.example"}, http.StatusFound},
	} {
		t.Run(name, func(t *testing.T) {
			a := setup(t, c.env)
			a.idp.claims = c.claims
			res, body := a.callback(t)
			if res.StatusCode != c.want {
				t.Fatalf("callback: %d %s", res.StatusCode, body)
			}
			if c.want == http.StatusForbidden && (res.Header.Get("Content-Type") != "application/problem+json" || strings.Contains(body, "acme")) {
				t.Errorf("%s %s", res.Header.Get("Content-Type"), body)
			}
			me := http.StatusOK
			if c.want != http.StatusFound {
				me = http.StatusUnauthorized
			}
			if res, _ := a.do(t, http.MethodGet, "/me"); res.StatusCode != me {
				t.Errorf("/me: %d, want %d", res.StatusCode, me)
			}
		})
	}
}

func TestAllowedDomainsApplyToBearerTokens(t *testing.T) {
	a := setup(t, "TEGEL_OIDC_ALLOWED_DOMAINS=acme.com")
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
	for env, want := range map[string]string{
		"TEGEL_OIDC_ALLOWED_DOMAINS=acme.com":         "acme.com",
		"TEGEL_OIDC_ALLOWED_DOMAINS=acme.com,acme.se": "*",
		"TEGEL_OIDC_CLIENT_ID=shop":                   "",
	} {
		a := setup(t, env)
		res, _ := a.do(t, http.MethodGet, "/auth/login")
		u, err := url.Parse(res.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if q := u.Query(); q.Get("hd") != want || q.Has("hd") != (want != "") {
			t.Errorf("%s: %s", env, u.RawQuery)
		}
	}
}

func TestAllowedDomainsAreValidated(t *testing.T) {
	for _, bad := range []string{"*", "@acme.com", "anna@acme.com", "https://acme.com", "*.acme.com", "acme"} {
		app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_OIDC_ISSUER=http://127.0.0.1:1", "TEGEL_OIDC_CLIENT_ID=shop", "TEGEL_OIDC_ALLOWED_DOMAINS="+bad))
		oidc.New(app, oidc.WithSession(session.New(app)))
		if err := app.Err(); err == nil || !strings.Contains(err.Error(), "allowed_domains") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
