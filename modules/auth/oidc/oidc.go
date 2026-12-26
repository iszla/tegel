// Package oidc signs users in with an OpenID Connect provider (Keycloak,
// Entra ID, Auth0, Zitadel, Google, …). It offers two things:
//
//   - Bearer: validates JWT access tokens for API clients.
//   - The BFF login flow for browser apps (enabled with WithSession). The
//     server runs the authorization code flow with PKCE and keeps the tokens.
//     The browser only gets the session cookie.
package oidc

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	jose "github.com/go-jose/go-jose/v4"
	"golang.org/x/oauth2"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/tenant"
)

// Config is the oidc config section.
type Config struct {
	Issuer       string   `config:"issuer"`
	ClientID     string   `config:"client_id"`
	ClientSecret string   `config:"client_secret"`
	Scopes       []string `config:"scopes"`
	// RedirectURL is the callback URL registered at the provider. Empty
	// derives it from the request (scheme, host, the tenant's prefix in
	// path mode, CallbackPath).
	RedirectURL string `config:"redirect_url"`
	// Audience is the aud bearer tokens must carry (default: ClientID).
	Audience string `config:"audience"`
	// RolesClaim is a dot path to the roles array, e.g. realm_access.roles.
	RolesClaim            string `config:"roles_claim"`
	LoginPath             string `config:"login_path"`
	CallbackPath          string `config:"callback_path"`
	LogoutPath            string `config:"logout_path"`
	PostLogoutRedirectURL string `config:"post_logout_redirect_url"`
	// BackchannelLogout serves BackchannelLogoutPath, where the provider
	// reports that a user's sessions must end.
	BackchannelLogout     bool   `config:"backchannel_logout"`
	BackchannelLogoutPath string `config:"backchannel_logout_path"`
	// SigningAlgs are the token signature algorithms to accept. Empty uses
	// the provider's discovery list, minus the algorithms go-oidc doesn't
	// know, such as ML-DSA-65: list those here to accept them.
	SigningAlgs []string `config:"signing_algs"`
	// AllowedDomains lets in only accounts of these Google Workspace
	// domains, by the hd claim. Only Google sends it: with any other
	// provider, this refuses everyone.
	AllowedDomains []string `config:"allowed_domains"`
}

// DefaultConfig returns the defaults.
func DefaultConfig() Config {
	return Config{
		Scopes:       []string{gooidc.ScopeOpenID, "profile", "email"},
		RolesClaim:   "roles",
		LoginPath:    "/auth/login",
		CallbackPath: "/auth/callback",
		LogoutPath:   "/auth/logout",

		BackchannelLogout:     true,
		BackchannelLogoutPath: "/auth/backchannel-logout",
	}
}

// Option changes the defaults in code; config still overrides them.
type Option func(*OIDC)

// WithSession enables the browser login flow, keeping state and tokens in
// the session.
func WithSession(sm *session.Manager) Option { return func(o *OIDC) { o.sessions = sm } }

// WithHTTPClient sets the client used to talk to the provider.
func WithHTTPClient(c *http.Client) Option { return func(o *OIDC) { o.client = c } }

// WithRolesClaim sets the dot path of the roles claim.
func WithRolesClaim(path string) Option { return func(o *OIDC) { o.cfg.RolesClaim = path } }

// WithClock replaces time.Now (tests).
func WithClock(now func() time.Time) Option { return func(o *OIDC) { o.now = now } }

// OIDC talks to one OpenID provider.
type OIDC struct {
	cfg      Config
	sessions *session.Manager
	client   *http.Client
	log      *slog.Logger
	now      func() time.Time
	db       *db.DB // set by WithUserStore
	onDelete []func(ctx context.Context, id string) error

	mu       sync.Mutex
	provider *gooidc.Provider
	issuer   string
	keys     *keySet
	algs     []string // signing algorithms tokens may use
	// reasked is when the provider was last asked again for an algorithm
	// it hadn't listed; at most every refetchAfter.
	reasked time.Time
	endSess string
	attempt chan struct{} // closed when the discovery in progress ends
	failed  error         // the last discovery error, until retryAt
	retryAt time.Time
}

// flowLifetime is how long a session created by the login route lasts
// unless the login completes.
const flowLifetime = 10 * time.Minute

// bearerScheme names the authenticator of the provider's access tokens.
const bearerScheme = "oidc"

// UsernameAttr is the principal attribute with the preferred_username claim.
const UsernameAttr = "username"

const (
	flowKey    = "tegel.oidc.flow"
	idTokenKey = "tegel.oidc.id_token" //nolint:gosec // a session key name, not a credential
)

// New configures the provider. Discovery happens on first use (and is
// attempted at start), so an unreachable provider doesn't stop the app from
// starting; requests needing it get 503 until it is back.
func New(app *core.App, opts ...Option) *OIDC {
	o := &OIDC{cfg: DefaultConfig(), client: &http.Client{Timeout: 10 * time.Second}, log: app.Logger("auth.oidc"), now: time.Now}
	for _, opt := range opts {
		opt(o)
	}
	if err := app.Bind("oidc", &o.cfg); err != nil {
		return o
	}
	if o.cfg.Audience == "" {
		o.cfg.Audience = o.cfg.ClientID
	}
	if err := o.validate(); err != nil {
		app.AddError(fmt.Errorf("oidc: %w", err))
		return o
	}
	o.initUsers(app)
	app.Hook(core.Hook{Name: "oidc", Start: func(ctx context.Context) error {
		if o.sessions != nil && o.sessions.SameSite() == http.SameSiteStrictMode {
			// The callback is a redirect from the provider; from another
			// site, the browser leaves a Strict cookie (and the flow) out.
			o.log.WarnContext(ctx, "session cookie.same_site is strict: browsers drop the cookie on the redirect back from a provider on another site, so logins fail with \"invalid or expired login attempt\"; use lax", "issuer", o.cfg.Issuer)
		}
		if _, err := o.discover(ctx); err != nil {
			o.log.WarnContext(ctx, "OpenID provider not reachable yet; retrying on first use", "issuer", o.cfg.Issuer, "err", err)
		}
		return nil
	}})
	if o.sessions != nil {
		app.Routes(func(r chi.Router) {
			r.Get(o.cfg.LoginPath, o.login)
			r.Get(o.cfg.CallbackPath, o.callback)
			r.Post(o.cfg.LogoutPath, o.logout)
			if o.cfg.BackchannelLogout {
				r.Post(o.cfg.BackchannelLogoutPath, o.backchannelLogout)
			}
		})
	}
	return o
}

func (o *OIDC) validate() error {
	var errs []error
	if o.cfg.Issuer == "" {
		errs = append(errs, errors.New("issuer is required"))
	}
	if o.sessions != nil && o.cfg.ClientID == "" {
		errs = append(errs, errors.New("client_id is required for the login flow"))
	}
	if o.sessions == nil && o.cfg.Audience == "" {
		errs = append(errs, errors.New("audience (or client_id) is required to validate bearer tokens"))
	}
	if o.cfg.RedirectURL != "" {
		if u, err := url.Parse(o.cfg.RedirectURL); err != nil || !u.IsAbs() {
			errs = append(errs, fmt.Errorf("redirect_url %q must be an absolute URL", o.cfg.RedirectURL))
		}
	}
	for _, d := range o.cfg.AllowedDomains {
		if !strings.Contains(d, ".") || strings.ContainsAny(d, "*@:/ ") {
			errs = append(errs, fmt.Errorf("allowed_domains: %q must be a domain such as example.com", d))
		}
	}
	return errors.Join(errs...)
}

// retryDiscoveryAfter is how long a failed discovery is remembered: until
// then, requests answer 503 at once instead of each trying again.
const retryDiscoveryAfter = 5 * time.Second

// discover fetches the provider metadata once it succeeds. One attempt runs
// at a time, outside the lock; callers arriving meanwhile wait for it (or
// their context) and share its result.
func (o *OIDC) discover(ctx context.Context) (*gooidc.Provider, error) {
	for {
		o.mu.Lock()
		switch {
		case o.provider != nil:
			p := o.provider
			o.mu.Unlock()
			return p, nil
		case o.failed != nil && o.now().Before(o.retryAt):
			err := o.failed
			o.mu.Unlock()
			return nil, err
		case o.attempt != nil:
			done := o.attempt
			o.mu.Unlock()
			select {
			case <-done:
				continue
			case <-ctx.Done():
				return nil, fmt.Errorf("%w: %w", auth.ErrUnavailable, ctx.Err())
			}
		}
		done := make(chan struct{})
		o.attempt = done
		o.mu.Unlock()

		p, err := o.fetchProvider(ctx)

		o.mu.Lock()
		o.attempt = nil
		o.failed = err
		if err != nil {
			o.retryAt = o.now().Add(retryDiscoveryAfter)
		}
		o.mu.Unlock()
		close(done)
		return p, err
	}
}

// fetchProvider runs discovery and, on success, stores the provider.
func (o *OIDC) fetchProvider(ctx context.Context) (*gooidc.Provider, error) {
	// The provider keeps this context (and its client) for later calls,
	// so it must outlive the request.
	pctx := gooidc.ClientContext(context.WithoutCancel(ctx), o.client)
	p, err := gooidc.NewProvider(pctx, o.cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", auth.ErrUnavailable, err)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	var meta struct {
		Issuer     string   `json:"issuer"`
		JWKS       string   `json:"jwks_uri"`
		EndSession string   `json:"end_session_endpoint"`
		Algs       []string `json:"id_token_signing_alg_values_supported"`
	}
	_ = p.Claims(&meta)
	o.provider, o.issuer, o.endSess = p, meta.Issuer, meta.EndSession
	o.algs = o.cfg.SigningAlgs
	if len(o.algs) == 0 {
		// The discovery list, minus the algorithms tegel can't verify
		// (keySet verifies ML-DSA-65 too, which go-oidc doesn't know).
		// Empty leaves go-oidc's default, RS256.
		for _, a := range meta.Algs {
			if slices.Contains(verifiableAlgs(), a) {
				o.algs = append(o.algs, a)
			}
		}
	}
	o.keys = newKeySet(meta.JWKS, o.client, o.algs)
	return p, nil
}

// verifier checks tokens for clientID (the aud they must carry) against the
// provider's long-lived key set.
func (o *OIDC) verifier(clientID string) *gooidc.IDTokenVerifier {
	o.mu.Lock()
	defer o.mu.Unlock()
	cfg := &gooidc.Config{ClientID: clientID, SupportedSigningAlgs: o.algs}
	return gooidc.NewVerifier(o.issuer, o.keys, cfg)
}

// verify checks raw for clientID. A token signed with an algorithm tegel can
// verify but the provider didn't list when it was asked (grind lists
// ML-DSA-65 once an app uses it) makes it ask the provider again, at most
// every refetchAfter, and try once more. Configured signing_algs are final.
func (o *OIDC) verify(ctx context.Context, clientID, raw string) (*gooidc.IDToken, error) {
	tok, err := o.verifier(clientID).Verify(ctx, raw)
	if err == nil || len(o.cfg.SigningAlgs) > 0 || !o.reask(ctx, raw) {
		return tok, err
	}
	return o.verifier(clientID).Verify(ctx, raw)
}

// reask asks the provider for its metadata again when raw's algorithm is
// one tegel verifies but missing from the list; it reports whether it did.
func (o *OIDC) reask(ctx context.Context, raw string) bool {
	alg := tokenAlg(raw)
	o.mu.Lock()
	if alg == "" || slices.Contains(o.algs, alg) || o.now().Sub(o.reasked) < refetchAfter {
		o.mu.Unlock()
		return false
	}
	o.reasked = o.now()
	o.mu.Unlock()
	_, err := o.fetchProvider(ctx)
	return err == nil
}

// tokenAlg is the signature algorithm in raw's header when tegel can
// verify it, else "".
func tokenAlg(raw string) string {
	var algs []jose.SignatureAlgorithm
	for _, a := range verifiableAlgs() {
		algs = append(algs, jose.SignatureAlgorithm(a))
	}
	jws, err := jose.ParseSignedCompact(raw, algs)
	if err != nil || len(jws.Signatures) != 1 {
		return ""
	}
	return jws.Signatures[0].Header.Algorithm
}

// Bearer returns an authenticator for JWT access tokens issued by the
// provider for Audience. Bearer tokens that aren't JWTs are left to other
// authenticators. ID tokens are refused: they prove a login to the client
// and are not meant for calling APIs.
func (o *OIDC) Bearer() auth.Authenticator {
	return auth.Bearer(bearerScheme, func(ctx context.Context, token string) (*auth.Principal, error) {
		if strings.Count(token, ".") != 2 {
			return nil, nil
		}
		if _, err := o.discover(ctx); err != nil {
			return nil, err
		}
		var fetchErr error
		tok, err := o.verify(withFetchErr(ctx, &fetchErr), o.cfg.Audience, token)
		if fetchErr != nil {
			return nil, fmt.Errorf("%w: %w", auth.ErrUnavailable, fetchErr)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", auth.ErrInvalidCredentials, err)
		}
		if isIDToken(tok) {
			return nil, fmt.Errorf("%w: an ID or logout token is not an access token", auth.ErrInvalidCredentials)
		}
		return o.principal(tok)
	})
}

// isIDToken recognises ID tokens by the claims only they carry: nonce,
// at_hash and c_hash (OpenID Connect Core 2), or Keycloak's typ "ID". It
// also catches back-channel logout tokens, by their event.
func isIDToken(tok *gooidc.IDToken) bool {
	var c struct {
		Nonce  string                     `json:"nonce"`
		AtHash string                     `json:"at_hash"`
		CHash  string                     `json:"c_hash"`
		Typ    string                     `json:"typ"`
		Events map[string]json.RawMessage `json:"events"`
	}
	if err := tok.Claims(&c); err != nil {
		return true
	}
	return c.Nonce != "" || c.AtHash != "" || c.CHash != "" || strings.EqualFold(c.Typ, "ID") || isLogoutToken(c.Events)
}

func (o *OIDC) principal(tok *gooidc.IDToken) (*auth.Principal, error) {
	var claims map[string]any
	if err := tok.Claims(&claims); err != nil {
		return nil, err
	}
	str := func(k string) string { s, _ := claims[k].(string); return s }
	if !o.allowed(str("hd")) {
		return nil, fmt.Errorf("%w: hd %q is not in allowed_domains", errDomain, str("hd"))
	}
	p := &auth.Principal{Subject: tok.Subject, Roles: stringsAt(claims, o.cfg.RolesClaim)}
	for _, k := range []string{"name", "preferred_username", "email"} {
		if p.Name = str(k); p.Name != "" {
			break
		}
	}
	for attr, claim := range map[string]string{"email": "email", UsernameAttr: "preferred_username"} {
		if v := str(claim); v != "" {
			if p.Attrs == nil {
				p.Attrs = map[string]string{}
			}
			p.Attrs[attr] = v
		}
	}
	return p, nil
}

// errDomain refuses an account outside AllowedDomains.
var errDomain = fmt.Errorf("%w: account of another organisation", auth.ErrInvalidCredentials)

// allowed reports whether an account of the Google Workspace domain hd may
// come in. The email's domain says nothing: a personal Google account can
// have any address.
func (o *OIDC) allowed(hd string) bool {
	return len(o.cfg.AllowedDomains) == 0 ||
		slices.ContainsFunc(o.cfg.AllowedDomains, func(d string) bool { return strings.EqualFold(d, hd) })
}

// domainHint asks Google to offer only accounts that may come in. Otherwise
// a browser with one, personal account is sent back with it every time.
// It is only a hint: the ID token's hd claim decides.
func (o *OIDC) domainHint() []oauth2.AuthCodeOption {
	switch len(o.cfg.AllowedDomains) {
	case 0:
		return nil
	case 1:
		return []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("hd", o.cfg.AllowedDomains[0])}
	default:
		return []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("hd", "*")}
	}
}

// stringsAt reads a string array at a dot path in claims.
func stringsAt(claims map[string]any, path string) []string {
	var cur any = claims
	for part := range strings.SplitSeq(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[part]
	}
	list, _ := cur.([]any)
	out := make([]string, 0, len(list))
	for _, v := range list {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

type flow struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	ReturnTo string `json:"return_to"`
}

func randomString() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// localPath accepts only same-site paths, so the login can't be used as an
// open redirect.
func localPath(p string) string {
	// Browsers drop tabs and newlines and read a backslash as "/", so "/\t/host"
	// would become "//host": refuse control characters and backslashes
	// outright. A backslash anywhere counts: http.Redirect cleans the path,
	// which turns "/./\host" into "/\host".
	if strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f || r == '\\' }) ||
		!strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") {
		return "/"
	}
	if u, err := url.Parse(p); err != nil || u.Scheme != "" || u.Host != "" {
		return "/"
	}
	return p
}

func (o *OIDC) oauth(r *http.Request, p *gooidc.Provider) *oauth2.Config {
	redirect := o.cfg.RedirectURL
	if redirect == "" {
		scheme := "http"
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			scheme = "https"
		}
		redirect = scheme + "://" + r.Host + tenant.Prefix(r.Context()) + o.cfg.CallbackPath
	}
	return &oauth2.Config{
		ClientID: o.cfg.ClientID, ClientSecret: o.cfg.ClientSecret,
		Endpoint: p.Endpoint(), RedirectURL: redirect, Scopes: o.cfg.Scopes,
	}
}

func (o *OIDC) fail(w http.ResponseWriter, r *http.Request, err error, status int, detail string) {
	if errors.Is(err, auth.ErrUnavailable) {
		status, detail = http.StatusServiceUnavailable, ""
	}
	o.log.WarnContext(r.Context(), "login failed", "err", err)
	problem.Write(w, r, problem.New(status, detail))
}

func (o *OIDC) login(w http.ResponseWriter, r *http.Request) {
	p, err := o.discover(r.Context())
	if err != nil {
		o.fail(w, r, err, http.StatusServiceUnavailable, "")
		return
	}
	f := flow{State: randomString(), Nonce: randomString(), Verifier: oauth2.GenerateVerifier(), ReturnTo: localPath(r.URL.Query().Get("return_to"))}
	s := session.From(r.Context())
	if s.IsNew() {
		// A session made just for this attempt: abandoned (or scripted)
		// attempts mustn't each hold a store entry for the idle timeout.
		s.ExpireWithin(flowLifetime)
	}
	if err := s.Set(flowKey, f); err != nil {
		o.fail(w, r, err, http.StatusInternalServerError, "")
		return
	}
	opts := append(o.domainHint(), gooidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier))
	target := o.oauth(r, p).AuthCodeURL(f.State, opts...)
	//nolint:gosec // the target is the provider's discovered authorization endpoint
	http.Redirect(w, r, target, http.StatusFound)
}

func (o *OIDC) callback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s := session.From(ctx)
	f, ok := session.Get[flow](s, flowKey)
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		s.Delete(flowKey)
		o.fail(w, r, errors.New(e), http.StatusUnauthorized, "login was not completed: "+e)
		return
	}
	if !ok || q.Get("state") != f.State {
		o.fail(w, r, errors.New("state mismatch"), http.StatusBadRequest, "invalid or expired login attempt; start again")
		return
	}
	s.Delete(flowKey)
	p, err := o.discover(ctx)
	if err != nil {
		o.fail(w, r, err, http.StatusServiceUnavailable, "")
		return
	}
	cctx := gooidc.ClientContext(ctx, o.client)
	tok, err := o.oauth(r, p).Exchange(cctx, q.Get("code"), oauth2.VerifierOption(f.Verifier))
	if err != nil {
		o.fail(w, r, err, http.StatusUnauthorized, "the provider rejected the login")
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	id, err := o.verify(ctx, o.cfg.ClientID, raw)
	if err != nil || id.Nonce != f.Nonce {
		o.fail(w, r, fmt.Errorf("id token: %w", errors.Join(err, errors.New("or nonce mismatch"))), http.StatusUnauthorized, "invalid ID token")
		return
	}
	principal, err := o.principal(id)
	if errors.Is(err, errDomain) {
		o.fail(w, r, err, http.StatusForbidden, "this account doesn't belong to an organisation that may sign in here; use your work account")
		return
	}
	if err != nil {
		o.fail(w, r, err, http.StatusUnauthorized, "invalid ID token")
		return
	}
	if err := o.record(ctx, principal, id.IssuedAt); err != nil {
		o.fail(w, r, err, http.StatusInternalServerError, "")
		return
	}
	if err := auth.Login(ctx, principal); err != nil {
		o.fail(w, r, err, http.StatusInternalServerError, "")
		return
	}
	if err := s.Set(idTokenKey, raw); err != nil {
		o.fail(w, r, err, http.StatusInternalServerError, "")
		return
	}
	//nolint:gosec // localPath allows only same-site paths
	http.Redirect(w, r, localPath(f.ReturnTo), http.StatusFound)
}

func (o *OIDC) logout(w http.ResponseWriter, r *http.Request) {
	s := session.From(r.Context())
	idToken, _ := session.Get[string](s, idTokenKey)
	auth.Logout(r.Context())
	target := o.cfg.PostLogoutRedirectURL
	if target == "" {
		target = "/"
	}
	if p, err := o.discover(r.Context()); err == nil && o.endSess != "" && p != nil {
		v := url.Values{"client_id": {o.cfg.ClientID}}
		if idToken != "" {
			v.Set("id_token_hint", idToken)
		}
		if o.cfg.PostLogoutRedirectURL != "" {
			v.Set("post_logout_redirect_uri", o.cfg.PostLogoutRedirectURL)
		}
		target = o.endSess + "?" + v.Encode()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}
