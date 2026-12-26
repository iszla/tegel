package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/iszla/tegel/modules/session"
)

// Reauthenticator is an Authenticator that can tell cheaply whether what it
// accepted is still valid, by reading it from its store again. Session and
// Tokens implement it.
type Reauthenticator interface {
	Authenticator
	// Reauthenticate is Authenticate for a request that was accepted
	// earlier and is still open. It must not count as use: no session or
	// token is extended or marked by it.
	Reauthenticate(r *http.Request) (*Principal, error)
}

type recheckKey struct{}

// Recheck reports whether the principal in ctx would still be accepted. It
// is for requests that stay open, such as event streams, which would
// otherwise go on after a sign-out: give it to sse.Options.Recheck.
//
// Sessions and API tokens are read from their store again, without
// extending them. Other schemes aren't authenticated again. For all of them
// the principal must not have expired, and must pass CheckSubjects. An
// error means that it couldn't be checked. Without a principal it is false.
func Recheck(ctx context.Context) (bool, error) {
	if check, ok := ctx.Value(recheckKey{}).(func(context.Context) error); ok {
		err := check(ctx)
		if errors.Is(err, ErrInvalidCredentials) {
			return false, nil
		}
		return err == nil, err
	}
	p, ok := From(ctx)
	return ok && !p.expired(), nil
}

func (p *Principal) expired() bool { return !p.Expires.IsZero() && !time.Now().Before(p.Expires) }

// rechecker returns the check for the request r, which au accepted as p.
func (a *Auth) rechecker(r *http.Request, au Authenticator, p *Principal) func(context.Context) error {
	return func(ctx context.Context) error {
		now := *p
		if re, ok := au.(Reauthenticator); ok {
			got, err := re.Reauthenticate(r.WithContext(ctx))
			if err != nil {
				return err
			}
			if got == nil || got.Subject != p.Subject {
				return ErrInvalidCredentials
			}
			now = *got
			now.Scheme = p.Scheme
		}
		if now.expired() {
			return ErrInvalidCredentials
		}
		return a.check(ctx, &now)
	}
}

// Reauthenticate implements Reauthenticator.
func (s *sessionAuth) Reauthenticate(r *http.Request) (*Principal, error) {
	ctx := r.Context()
	stored, err := session.From(ctx).Stored(ctx)
	if err != nil {
		return nil, err
	}
	p, ok := session.Get[Principal](stored, sessionKey)
	if !ok {
		return nil, nil
	}
	return &p, nil
}

// Reauthenticate implements Reauthenticator.
func (t *Tokens) Reauthenticate(r *http.Request) (*Principal, error) {
	p, _, _, err := t.find(r)
	return p, err
}
