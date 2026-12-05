package tracker

import (
	"context"
	"strings"

	"github.com/iszla/tegel/modules/auth/local"
)

// Person is a user as the service knows them.
type Person struct {
	ID, Name, AvatarURL string
}

// People connects the tracker to the service's users. The tracker owns no
// users: ids are stored as the service's ids, and who belongs to which
// tenant is authz's membership.
type People interface {
	// Get returns the people with ids; unknown ids are left out.
	Get(ctx context.Context, ids []string) (map[string]Person, error)
	// Search finds people whose name contains q, at most limit of them.
	Search(ctx context.Context, q string, limit int) ([]Person, error)
}

// LocalPeople uses tegel's local users.
func LocalPeople(users *local.Users) People { return localPeople{users} }

type localPeople struct{ users *local.Users }

func (l localPeople) Get(ctx context.Context, ids []string) (map[string]Person, error) {
	out := map[string]Person{}
	for _, id := range ids {
		if _, seen := out[id]; seen {
			continue
		}
		u, err := l.users.Get(ctx, id)
		if err != nil {
			continue // deleted users keep their tasks, without a name
		}
		out[id] = Person{ID: u.ID, Name: u.Username}
	}
	return out, nil
}

func (l localPeople) Search(ctx context.Context, q string, limit int) ([]Person, error) {
	users, err := l.users.List(ctx)
	if err != nil {
		return nil, err
	}
	q = strings.ToLower(q)
	out := []Person{}
	for _, u := range users {
		if len(out) == limit {
			break
		}
		if strings.Contains(strings.ToLower(u.Username), q) {
			out = append(out, Person{ID: u.ID, Name: u.Username})
		}
	}
	return out, nil
}
