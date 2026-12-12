package tracker

import (
	"context"
	"slices"

	"github.com/iszla/tegel/modules/auth"
)

// peopleScan is how many people a search looks through for members.
const peopleScan = 1000

// searchMembers finds the company's members whose name contains q, at most
// limit of them. The directory searches every user of the service, so the
// results are narrowed to the members.
func (t *Tracker) searchMembers(ctx context.Context, q string, limit int) ([]auth.Person, error) {
	found, err := t.ws.People.SearchPeople(ctx, q, peopleScan)
	if err != nil {
		return nil, err
	}
	members, err := t.az.Members(ctx)
	if err != nil {
		return nil, err
	}
	out := []auth.Person{}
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
