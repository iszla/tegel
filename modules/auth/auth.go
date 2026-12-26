// Package auth identifies who is calling (the Principal) and guards routes
// by role. Authenticators plug in the ways a caller can prove who they are:
// bearer tokens, HTTP Basic, sessions, API tokens, OIDC (auth/oidc).
package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/problem"
)

// ErrInvalidCredentials means the request carried credentials for a scheme,
// but they are wrong or expired. The request gets 401 unless another
// authenticator accepts it.
var ErrInvalidCredentials = errors.New("invalid credentials")

// ErrUnavailable means an authenticator can't check credentials right now,
// for example because the identity provider is unreachable. The request gets
// 503.
var ErrUnavailable = errors.New("authentication unavailable")

// Principal is the authenticated caller.
type Principal struct {
	// Subject is the stable ID of the user (or service) behind the request.
	Subject string            `json:"subject"`
	Name    string            `json:"name,omitempty"`
	Roles   []string          `json:"roles,omitempty"`
	Attrs   map[string]string `json:"attrs,omitempty"`
	// Scheme is the name of the authenticator that accepted the request.
	Scheme string `json:"scheme,omitempty"`
	// Guest is set for someone without an account, let in to one resource
	// through a link (ADR-0029). Require refuses guests unless the route
	// lets them in with Guests.
	Guest *Guest `json:"guest,omitempty"`
	// Expires, when set, is when the principal stops being accepted: the
	// request is then anonymous (session) or refused (other schemes).
	Expires time.Time `json:"expires,omitzero"`
}

// SubjectAttr is the Principal.Attrs key that names who a principal acts as
// in authz, when that isn't the user Subject: "app:<id>" for an installed
// app's token.
const SubjectAttr = "authz.subject"

// Guest is what a guest principal was let in to.
type Guest struct {
	Tenant   string `json:"tenant"`
	Resource string `json:"resource"` // e.g. "retro:<id>"
}

// NewGuest returns a principal for a guest of resource in tenant, named
// name, valid for ttl. Its subject is "guest:" and 128 random bits, so it
// is nobody's user id. Log it in with Login.
func NewGuest(tenantID, resource, name string, ttl time.Duration) *Principal {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return &Principal{
		Subject: "guest:" + hex.EncodeToString(b), Name: name,
		Guest: &Guest{Tenant: tenantID, Resource: resource}, Expires: time.Now().Add(ttl),
	}
}

// IsGuest reports whether p is a guest (ADR-0029).
func (p *Principal) IsGuest() bool { return p.Guest != nil }

// GuestOf reports whether p is a guest of resource in tenant.
func (p *Principal) GuestOf(tenantID, resource string) bool {
	return p.Guest != nil && p.Guest.Tenant == tenantID && p.Guest.Resource == resource
}

// HasRole reports whether p has role.
func (p *Principal) HasRole(role string) bool { return slices.Contains(p.Roles, role) }

// HasAnyRole reports whether p has at least one of roles.
func (p *Principal) HasAnyRole(roles ...string) bool {
	return slices.ContainsFunc(roles, p.HasRole)
}

// Scheme describes an authenticator for challenges and the OpenAPI spec.
type Scheme struct {
	// Name identifies the scheme in Schemes, Challenge and the spec.
	Name string
	// Type is the OpenAPI security scheme type: http or apiKey.
	Type string
	// HTTPScheme is bearer or basic for Type http.
	HTTPScheme string
	// In and ParamName locate an apiKey (e.g. cookie, __Host-session).
	In, ParamName string
	// BearerFormat documents the token format, e.g. JWT.
	BearerFormat string
	Description  string
	// Challenge is the WWW-Authenticate value sent with 401, if any.
	Challenge string
}

// Authenticator recognises one kind of credential. It returns (nil, nil)
// when the request carries none of its credentials, ErrInvalidCredentials
// (possibly wrapped) when they are wrong, and any other error when it can't
// tell (the request then fails with 500).
type Authenticator interface {
	Scheme() Scheme
	Authenticate(r *http.Request) (*Principal, error)
}

// Auth runs the authenticators on every request.
type Auth struct {
	authenticators []Authenticator
	checks         []func(context.Context, *Principal) error
	log            *slog.Logger
}

// New installs authentication on app. Authenticators are tried in order.
// Construct it after session.New when using Session, so the session is
// available.
func New(app *core.App, authenticators ...Authenticator) *Auth {
	a := &Auth{authenticators: authenticators, log: app.Logger("auth")}
	if len(authenticators) == 0 {
		app.AddError(errors.New("auth: at least one authenticator is required"))
	}
	seen := map[string]bool{}
	for _, au := range authenticators {
		name := au.Scheme().Name
		if seen[name] {
			app.AddError(fmt.Errorf("auth: two authenticators are named %q", name))
		}
		seen[name] = true
	}
	app.Use(a.middleware)
	return a
}

// CheckSubjects runs check on every principal an authenticator accepts,
// before the request goes on. Sessions and API tokens remember who logged
// in, so this is where a user who was disabled or deleted since loses
// access: check returns ErrInvalidCredentials (401) for them, nil for
// principals it has no say over, and any other error when it can't tell.
// A rejected session principal leaves the request anonymous instead.
// check gets a copy of the principal, with its Scheme set, and may narrow it, e.g. drop roles the
// user has lost; replace slices and maps rather than changing them in place.
// Call it before the app starts, e.g. a.CheckSubjects(users.Active).
func (a *Auth) CheckSubjects(check func(ctx context.Context, p *Principal) error) {
	a.checks = append(a.checks, check)
}

func (a *Auth) check(ctx context.Context, p *Principal) error {
	for _, c := range a.checks {
		if err := c(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// Schemes describes the installed authenticators.
func (a *Auth) Schemes() []Scheme {
	out := make([]Scheme, 0, len(a.authenticators))
	for _, au := range a.authenticators {
		out = append(out, au.Scheme())
	}
	return out
}

type ctxKey struct{}

// From returns the authenticated principal, if any.
func From(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(*Principal)
	return p, ok
}

// WithPrincipal returns ctx carrying p, e.g. for tests or background jobs
// acting on behalf of a user.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

func (a *Auth) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		invalid := false
		for _, au := range a.authenticators {
			p, err := au.Authenticate(r)
			if err == nil && p != nil {
				cp := *p // checks may narrow it; the authenticator's value stays as is
				p = &cp
				p.Scheme = au.Scheme().Name
				if p.expired() {
					err = ErrInvalidCredentials
				} else {
					err = a.check(r.Context(), p)
				}
			}
			switch {
			case errors.Is(err, ErrInvalidCredentials):
				// A session the browser sends on its own isn't a credential
				// the client chose: a rejected one leaves the request
				// anonymous, so public pages, login and logout still work.
				if _, isSession := au.(*sessionAuth); !isSession {
					invalid = true
				}
				continue
			case errors.Is(err, ErrUnavailable):
				a.log.WarnContext(r.Context(), "authentication unavailable", "scheme", au.Scheme().Name, "err", err)
				problem.Write(w, r, problem.New(http.StatusServiceUnavailable, ""))
				return
			case err != nil:
				a.log.ErrorContext(r.Context(), "authenticating request", "scheme", au.Scheme().Name, "err", err)
				problem.Write(w, r, problem.New(http.StatusInternalServerError, ""))
				return
			case p == nil:
				continue
			}
			ctx := context.WithValue(WithPrincipal(r.Context(), p), recheckKey{}, a.rechecker(r, au, p))
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		if invalid {
			a.deny(w, r, http.StatusUnauthorized, "invalid credentials", a.challenges(nil))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Rule narrows who may pass Require.
type Rule func(*Policy)

// Policy is the combined effect of rules. Integrations such as humaauth
// read it; applications use Rules.
type Policy struct {
	Roles     []string
	Schemes   []string
	Challenge []string
	// Guests lets guests through (ADR-0029); without it they get 403.
	Guests bool
}

// Roles lets through principals having at least one of roles.
func Roles(roles ...string) Rule { return func(p *Policy) { p.Roles = append(p.Roles, roles...) } }

// Schemes lets through principals authenticated by one of the named
// schemes. Challenges default to the same schemes.
func Schemes(names ...string) Rule {
	return func(p *Policy) { p.Schemes = append(p.Schemes, names...) }
}

// Guests lets guests through as well as everyone else the other rules
// allow. A route for guests must still check that the guest belongs to
// what it serves (Principal.GuestOf).
func Guests() Rule { return func(p *Policy) { p.Guests = true } }

// Challenge picks the schemes whose WWW-Authenticate challenge is sent with
// 401. Use it to keep browsers from showing a Basic login dialog on API
// routes.
func Challenge(names ...string) Rule {
	return func(p *Policy) { p.Challenge = append(p.Challenge, names...) }
}

// NewPolicy applies rules.
func NewPolicy(rules ...Rule) Policy {
	var p Policy
	for _, r := range rules {
		r(&p)
	}
	return p
}

// Require returns middleware that answers 401 for anonymous requests and
// 403 for principals the rules don't let through.
func (a *Auth) Require(rules ...Rule) func(http.Handler) http.Handler {
	pol := NewPolicy(rules...)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			status, challenges := a.Check(r.Context(), pol)
			if status != 0 {
				a.deny(w, r, status, "", challenges)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Check applies pol to the request context. It returns 0 when allowed, or
// the status to answer with plus the WWW-Authenticate challenges for 401.
func (a *Auth) Check(ctx context.Context, pol Policy) (int, []string) {
	p, ok := From(ctx)
	if !ok {
		names := pol.Challenge
		if len(names) == 0 {
			names = pol.Schemes
		}
		return http.StatusUnauthorized, a.challenges(names)
	}
	if p.IsGuest() && !pol.Guests {
		return http.StatusForbidden, nil
	}
	if len(pol.Schemes) > 0 && !slices.Contains(pol.Schemes, p.Scheme) {
		return http.StatusForbidden, nil
	}
	if len(pol.Roles) > 0 && !p.HasAnyRole(pol.Roles...) {
		return http.StatusForbidden, nil
	}
	return 0, nil
}

// challenges lists the WWW-Authenticate values of the named schemes, or of
// all schemes when names is empty, without duplicates.
func (a *Auth) challenges(names []string) []string {
	var out []string
	for _, au := range a.authenticators {
		s := au.Scheme()
		if s.Challenge == "" || (len(names) > 0 && !slices.Contains(names, s.Name)) || slices.Contains(out, s.Challenge) {
			continue
		}
		out = append(out, s.Challenge)
	}
	return out
}

func (a *Auth) deny(w http.ResponseWriter, r *http.Request, status int, detail string, challenges []string) {
	for _, c := range challenges {
		w.Header().Add("WWW-Authenticate", c)
	}
	problem.Write(w, r, problem.New(status, detail))
}
