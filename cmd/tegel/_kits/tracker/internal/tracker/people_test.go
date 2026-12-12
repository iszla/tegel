package tracker_test

import (
	"context"
	"errors"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
	"github.com/iszla/tegel/modules/auth"
)

// directory is a fake auth.Directory of one person; down makes it fail.
type directory struct{ down bool }

func (d directory) People(context.Context, []string) (map[string]auth.Person, error) {
	if d.down {
		return nil, errors.New("users unavailable")
	}
	return map[string]auth.Person{"u1": {ID: "u1", Name: "Anna"}}, nil
}

func (d directory) SearchPeople(_ context.Context, q string, limit int) ([]auth.Person, error) {
	if d.down || q != "an" || limit != 7 {
		return nil, errors.New("users unavailable")
	}
	return []auth.Person{{ID: "u1", Name: "Anna"}}, nil
}

func (directory) SignInURL() string { return "" }

func TestUserPeople(t *testing.T) {
	ctx := context.Background()
	p := tracker.UserPeople(directory{})
	want := tracker.Person{ID: "u1", Name: "Anna"}
	if got, err := p.Get(ctx, []string{"u1", "gone"}); err != nil || len(got) != 1 || got["u1"] != want {
		t.Fatalf("get: %+v, %v", got, err)
	}
	if got, err := p.Search(ctx, "an", 7); err != nil || len(got) != 1 || got[0] != want {
		t.Fatalf("search: %+v, %v", got, err)
	}
	down := tracker.UserPeople(directory{down: true})
	if _, err := down.Get(ctx, []string{"u1"}); err == nil {
		t.Fatal("a failing lookup must be reported")
	}
	if _, err := down.Search(ctx, "an", 7); err == nil {
		t.Fatal("a failing search must be reported")
	}
}
