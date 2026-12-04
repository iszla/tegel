package blog

import (
	"context"
	"slices"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/local"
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
	// Current is the signed-in user of ctx, and their role.
	Current(ctx context.Context) (Author, Role, bool)
	// Get returns the authors with ids; unknown ids are left out.
	Get(ctx context.Context, ids []string) (map[string]Author, error)
}

// LocalAuthors uses tegel's local users: the roles admin and blog-editor
// make an editor, blog-writer a writer.
func LocalAuthors(users *local.Users) Authors { return localAuthors{users} }

type localAuthors struct{ users *local.Users }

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

func (a localAuthors) Current(ctx context.Context) (Author, Role, bool) {
	p, ok := auth.From(ctx)
	if !ok {
		return Author{}, NoRole, false
	}
	role := roleOf(p)
	return Author{ID: p.Subject, Name: p.Name}, role, role != NoRole
}

func (a localAuthors) Get(ctx context.Context, ids []string) (map[string]Author, error) {
	out := map[string]Author{}
	for _, id := range ids {
		if _, seen := out[id]; seen {
			continue
		}
		u, err := a.users.Get(ctx, id)
		if err != nil {
			continue // deleted users keep their posts, without a name
		}
		out[id] = Author{ID: u.ID, Name: u.Username}
	}
	return out, nil
}
