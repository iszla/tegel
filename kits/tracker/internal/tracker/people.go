package tracker

import (
	"context"
	"slices"

	"github.com/iszla/tegel/modules/auth"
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

// peopleScan is how many people a search looks through for members.
const peopleScan = 1000

// searchMembers finds the tenant's members whose name contains q, at most
// limit of them. People searches every user of the service, so the
// results are narrowed to the members of the tenant.
func (t *Tracker) searchMembers(ctx context.Context, q string, limit int) ([]Person, error) {
	found, err := t.people.Search(ctx, q, peopleScan)
	if err != nil {
		return nil, err
	}
	members, err := t.az.Members(ctx)
	if err != nil {
		return nil, err
	}
	out := []Person{}
	for _, p := range found {
		if len(out) == limit {
			break
		}
		if _, ok := slices.BinarySearch(members, p.ID); ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// UserPeople uses the service's users, from auth/local or auth/oidc (there:
// everyone who has signed in).
func UserPeople(users auth.Directory) People { return userPeople{users} }

type userPeople struct{ users auth.Directory }

func (u userPeople) Get(ctx context.Context, ids []string) (map[string]Person, error) {
	found, err := u.users.People(ctx, ids)
	if err != nil {
		return nil, err
	}
	// Users who are gone keep their tasks, without a name.
	out := make(map[string]Person, len(found))
	for id, p := range found {
		out[id] = Person{ID: p.ID, Name: p.Name}
	}
	return out, nil
}

func (u userPeople) Search(ctx context.Context, q string, limit int) ([]Person, error) {
	found, err := u.users.SearchPeople(ctx, q, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Person, len(found))
	for i, p := range found {
		out[i] = Person{ID: p.ID, Name: p.Name}
	}
	return out, nil
}
