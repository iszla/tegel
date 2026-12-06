package tracker

import (
	"context"
	"slices"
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
