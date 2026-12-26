package live

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/tenant"
)

// Access decides who may listen: Grants for services with authz, SignedIn
// for those where everybody sees everything.
type Access interface {
	// Member reports whether p, a user, app or guest, may have streams in
	// the tenant in ctx at all.
	Member(ctx context.Context, p *auth.Principal) (bool, error)
	// Scopes lists the scopes on which p has permission in the tenant in
	// ctx, or reports that p has it on all.
	Scopes(ctx context.Context, p *auth.Principal, permission string) (scopes []string, all bool, err error)
}

// userOf returns the ID of the user p is. Apps and guests are none; a
// user's own API token is.
func userOf(p *auth.Principal) (string, bool) {
	if p.IsGuest() {
		return "", false
	}
	if s := p.Attrs[auth.SubjectAttr]; s != "" {
		return strings.CutPrefix(s, "user:")
	}
	return p.Subject, true
}

// Authz is what Grants needs of *authz.Authz. It is an interface so that a
// service with SignedIn doesn't compile authz, which would bring its tables.
type Authz interface {
	IsMember(ctx context.Context, user string) (bool, error)
	ScopesOf(ctx context.Context, p *auth.Principal, permission string) (scopes []string, all bool, err error)
}

type grants struct{ az Authz }

// Grants lets the members of a tenant listen, and its guests (ADR-0029).
// What they get depends on their grants. Wire az.OnChange to
// Live.Invalidate, so that changes reach open streams at once.
func Grants(az Authz) Access { return grants{az} }

func (g grants) Member(ctx context.Context, p *auth.Principal) (bool, error) {
	if p.IsGuest() {
		return p.Guest.Tenant == tenant.From(ctx), nil
	}
	user, ok := userOf(p)
	if !ok {
		return false, nil
	}
	return g.az.IsMember(ctx, user)
}

func (g grants) Scopes(ctx context.Context, p *auth.Principal, permission string) ([]string, bool, error) {
	return g.az.ScopesOf(ctx, p, permission)
}

type signedIn struct{ tenants *tenant.Resolver }

// SignedIn lets every signed-in user listen, but no apps or guests. It is
// for services without permissions and with one tenant: startup fails in
// other tenant modes, where the users of one tenant could listen to
// another. Events can only have the scopes "" and "user:<id>".
func SignedIn(tenants *tenant.Resolver) Access { return signedIn{tenants} }

func (signedIn) Member(_ context.Context, p *auth.Principal) (bool, error) {
	_, ok := userOf(p)
	return ok, nil
}

func (signedIn) Scopes(context.Context, *auth.Principal, string) ([]string, bool, error) {
	return nil, false, nil
}

func (s signedIn) validate() error {
	if mode := s.tenants.Mode(); mode != tenant.Single {
		return fmt.Errorf("live: SignedIn needs tenant mode %q, not %q: users of one tenant could listen to another; use Grants", tenant.Single, mode)
	}
	return nil
}

// checkScope refuses scopes that nobody has: the event would reach nobody.
func (signedIn) checkScope(scope string) error {
	if scope == "" || strings.HasPrefix(scope, "user:") {
		return nil
	}
	return fmt.Errorf("live: nobody has the scope %q with SignedIn, only \"\" and \"user:<id>\" work", scope)
}

// checkEvent refuses an event that can't be sent.
func (l *Live) checkEvent(topic, scope string) error {
	if topic == "" {
		return errors.New("live: empty topic")
	}
	if c, ok := l.access.(interface{ checkScope(scope string) error }); ok {
		return c.checkScope(scope)
	}
	return nil
}
