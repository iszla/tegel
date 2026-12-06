package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/iszla/tegel/modules/session"
)

// bearerToken returns the token of an "Authorization: Bearer" header.
func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if len(h) < 7 || !strings.EqualFold(h[:7], "bearer ") {
		return "", false
	}
	tok := strings.TrimSpace(h[7:])
	return tok, tok != ""
}

type bearer struct {
	name   string
	verify func(ctx context.Context, token string) (*Principal, error)
}

// Bearer authenticates "Authorization: Bearer <token>" with verify, which
// returns ErrInvalidCredentials for tokens it rejects.
func Bearer(name string, verify func(ctx context.Context, token string) (*Principal, error)) Authenticator {
	return &bearer{name: name, verify: verify}
}

func (b *bearer) Scheme() Scheme {
	return Scheme{Name: b.name, Type: "http", HTTPScheme: "bearer", Challenge: "Bearer"}
}

func (b *bearer) Authenticate(r *http.Request) (*Principal, error) {
	tok, ok := bearerToken(r)
	if !ok {
		return nil, nil
	}
	return b.verify(r.Context(), tok)
}

type basic struct {
	name   string
	verify func(ctx context.Context, user, password string) (*Principal, error)
}

// Basic authenticates HTTP Basic credentials with verify. name is also the
// realm. Prefer it only for clients that can't do better, such as WebDAV
// clients, and only over HTTPS.
func Basic(name string, verify func(ctx context.Context, user, password string) (*Principal, error)) Authenticator {
	return &basic{name: name, verify: verify}
}

func (b *basic) Scheme() Scheme {
	return Scheme{Name: b.name, Type: "http", HTTPScheme: "basic", Challenge: `Basic realm="` + b.name + `", charset="UTF-8"`}
}

func (b *basic) Authenticate(r *http.Request) (*Principal, error) {
	user, pass, ok := r.BasicAuth()
	if !ok {
		return nil, nil
	}
	return b.verify(r.Context(), user, pass)
}

const sessionKey = "tegel.auth.principal"

type sessionAuth struct{ cookie string }

// Session authenticates principals stored by Login in the request's
// session (see modules/session).
func Session(sm *session.Manager) Authenticator { return &sessionAuth{cookie: sm.CookieName()} }

func (s *sessionAuth) Scheme() Scheme {
	return Scheme{Name: "session", Type: "apiKey", In: "cookie", ParamName: s.cookie}
}

func (s *sessionAuth) Authenticate(r *http.Request) (*Principal, error) {
	p, ok := session.Get[Principal](session.From(r.Context()), sessionKey)
	if !ok {
		return nil, nil
	}
	return &p, nil
}

// Login stores p in the request's session under a fresh session token, so
// later requests authenticate through Session. The session's owner is
// p.Subject, so sm.DestroyOwner(ctx, p.Subject, nil) logs them out
// everywhere. It fails outside the session middleware (no session.New),
// where nothing would be saved.
func Login(ctx context.Context, p *Principal) error {
	s := session.From(ctx)
	if s.Detached() {
		return errors.New("auth: login needs the session middleware; call session.New(app)")
	}
	s.Renew()
	s.SetOwner(p.Subject)
	return s.Set(sessionKey, p)
}

// Logout destroys the request's session.
func Logout(ctx context.Context) { session.From(ctx).Destroy() }
