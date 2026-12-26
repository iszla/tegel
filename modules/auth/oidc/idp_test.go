package oidc_test

import (
	"crypto"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// idp is a minimal OpenID provider: discovery, JWKS, an authorize endpoint
// that logs in "anna" immediately, and a token endpoint.
type idp struct {
	*httptest.Server
	t      *testing.T
	key    crypto.Signer
	signer jose.Signer

	mu        sync.Mutex
	codes     map[string]codeGrant
	lastToken url.Values
	claims    map[string]any // added to the next ID tokens
	// advertised replaces id_token_signing_alg_values_supported when set,
	// as grind lists ML-DSA-65 only once an app uses it.
	advertised  []string
	discoveries int
	issuer      string // announced instead of URL when set
}

func (p *idp) advertise(algs ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.advertised = algs
}

type codeGrant struct {
	nonce, challenge, redirect string
}

// newIDP signs with RS256, or with ML-DSA-65 when alg says so.
func newIDP(t *testing.T, alg ...jose.SignatureAlgorithm) *idp {
	t.Helper()
	sigAlg := jose.RS256
	if len(alg) > 0 {
		sigAlg = alg[0]
	}
	var key crypto.Signer
	var err error
	if sigAlg == jose.MLDSA65 {
		key, err = mldsa.GenerateKey(mldsa.MLDSA65())
	} else {
		key, err = rsa.GenerateKey(rand.Reader, 2048)
	}
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: sigAlg, Key: key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	p := &idp{t: t, key: key, signer: signer, codes: map[string]codeGrant{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		p.mu.Lock()
		algs := []string{string(sigAlg)}
		if p.advertised != nil {
			algs = p.advertised
		}
		p.discoveries++
		issuer := p.URL
		if p.issuer != "" {
			issuer = p.issuer
		}
		p.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                issuer,
			"authorization_endpoint":                p.URL + "/authorize",
			"token_endpoint":                        p.URL + "/token",
			"jwks_uri":                              p.URL + "/jwks",
			"end_session_endpoint":                  p.URL + "/logout",
			"id_token_signing_alg_values_supported": algs,
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: key.Public(), KeyID: "k1", Algorithm: string(sigAlg), Use: "sig"}}})
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != "shop" || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" {
			http.Error(w, "bad authorize request: "+r.URL.RawQuery, http.StatusBadRequest)
			return
		}
		p.mu.Lock()
		p.codes["code-1"] = codeGrant{nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: q.Get("redirect_uri")}
		p.mu.Unlock()
		http.Redirect(w, r, q.Get("redirect_uri")+"?code=code-1&state="+url.QueryEscape(q.Get("state")), http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p.mu.Lock()
		p.lastToken = r.PostForm
		g, ok := p.codes[r.PostForm.Get("code")]
		delete(p.codes, r.PostForm.Get("code"))
		p.mu.Unlock()
		if !ok || r.PostForm.Get("code_verifier") == "" || r.PostForm.Get("redirect_uri") != g.redirect {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
			return
		}
		claims := map[string]any{
			"aud": "shop", "sub": "u-1", "nonce": g.nonce, "name": "Anna Andersson",
			"email": "anna@example.com", "realm_access": map[string]any{"roles": []string{"admin"}},
		}
		p.mu.Lock()
		maps.Copy(claims, p.claims)
		p.mu.Unlock()
		idToken := p.sign(claims)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "opaque-access", "token_type": "Bearer", "expires_in": 300,
			"id_token": idToken, "refresh_token": "r-1",
		})
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	return p
}

// sign returns a JWT issued by the IdP with the given claims; iss, iat and
// exp are filled in unless set.
func (p *idp) sign(claims map[string]any) string {
	p.t.Helper()
	now := time.Now()
	full := map[string]any{"iss": p.URL, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix()}
	maps.Copy(full, claims)
	tok, err := jwt.Signed(p.signer).Claims(full).Serialize()
	if err != nil {
		p.t.Fatal(err)
	}
	return tok
}
