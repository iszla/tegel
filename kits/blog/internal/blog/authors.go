package blog

import (
	"context"
	"slices"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/tenant"
)

// Author is who wrote a post, as the service knows them.
type Author struct {
	ID, Name, URL, AvatarURL string
}

// Role is what a signed-in user may do with the blog.
type Role int

// Roles. Writers write and edit their own drafts and upload images;
// editors also edit anyone's posts and publish them.
const (
	NoRole Role = iota
	Writer
	Editor
)

// Authors connects the blog to the service's users. The blog owns no
// users: author IDs are stored as the service's IDs.
type Authors interface {
	// Current is the signed-in user of ctx and their role; false when
	// nobody is signed in. A user without a blog role is signed in with
	// NoRole, so the API answers 403, not 401.
	Current(ctx context.Context) (Author, Role, bool)
	// Get returns the authors with ids; unknown ids are left out.
	Get(ctx context.Context, ids []string) (map[string]Author, error)
}

// UserAuthors uses the service's users, from auth/local or auth/oidc. The
// roles admin and blog-editor make an editor, blog-writer a writer; with
// OpenID Connect they come from the provider's roles claim. Those roles are
// global, so when the service has more than one tenant they count only in
// the tenants where members says the user is a member; without members,
// nobody may write there.
func UserAuthors(users auth.Directory, tenants *tenant.Resolver, members Members) Authors {
	a := userAuthors{users: users, members: members}
	if tenants != nil {
		a.tenants = tenants
	}
	return a
}

type userAuthors struct {
	users   auth.Directory
	tenants interface{ All() []string }
	members Members
}

// Members says whether a user belongs to the tenant of ctx.
// *authz.Authz is one (authz.AddMember).
type Members interface {
	IsMember(ctx context.Context, user string) (bool, error)
}

func roleOf(p *auth.Principal) Role {
	switch {
	case p == nil:
		return NoRole
	case slices.Contains(p.Roles, "admin"), slices.Contains(p.Roles, "blog-editor"):
		return Editor
	case slices.Contains(p.Roles, "blog-writer"):
		return Writer
	}
	return NoRole
}

func (a userAuthors) Current(ctx context.Context) (Author, Role, bool) {
	p, ok := auth.From(ctx)
	if !ok {
		return Author{}, NoRole, false
	}
	role := roleOf(p)
	if role != NoRole && !a.belongs(ctx, p.Subject) {
		role = NoRole
	}
	return Author{ID: p.Subject, Name: p.Name}, role, true
}

// belongs reports whether user may use their role in the tenant of ctx:
// always with a single tenant, otherwise only as a member. Errors deny.
func (a userAuthors) belongs(ctx context.Context, user string) bool {
	if a.tenants != nil && len(a.tenants.All()) == 1 {
		return true
	}
	if _, ok := tenant.Lookup(ctx); !ok || a.members == nil {
		return false
	}
	ok, err := a.members.IsMember(ctx, user)
	return err == nil && ok
}

func (a userAuthors) Get(ctx context.Context, ids []string) (map[string]Author, error) {
	people, err := a.users.People(ctx, ids)
	if err != nil {
		return nil, err
	}
	// Users who are gone keep their posts, without a name.
	out := make(map[string]Author, len(people))
	for id, p := range people {
		out[id] = Author{ID: p.ID, Name: p.Name}
	}
	return out, nil
}
