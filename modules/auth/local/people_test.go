package local_test

import (
	"context"
	"slices"
	"testing"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/auth/local"
	"github.com/iszla/tegel/tegeltest"
)

var _ auth.Directory = (*local.Users)(nil)

func TestPeople(t *testing.T) {
	app, _, users := setup(t)
	tegeltest.Start(t, app)
	ctx := context.Background()
	ids := map[string]string{}
	for _, name := range []string{"anna_b", "annab", "bert"} {
		u, err := users.Create(ctx, local.NewUser{Username: name, Password: "correct horse"})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = u.ID
	}
	for q, want := range map[string][]string{"": {"anna_b", "annab", "bert"}, "ANNA": {"anna_b", "annab"}, "_": {"anna_b"}, "%": nil} {
		found, err := users.SearchPeople(ctx, q, 10)
		var names []string
		for _, p := range found {
			names = append(names, p.Name)
		}
		if err != nil || !slices.Equal(names, want) {
			t.Errorf("%q: got %v, %v; want %v", q, names, err, want)
		}
	}
	if found, _ := users.SearchPeople(ctx, "", 1); len(found) != 1 {
		t.Errorf("limit: %d", len(found))
	}
	got, err := users.People(ctx, []string{ids["bert"], ids["bert"], "usr_ghost"})
	if err != nil || len(got) != 1 || got[ids["bert"]].Name != "bert" {
		t.Fatalf("people: %+v, %v", got, err)
	}
	if users.SignInURL() != "" {
		t.Fatal("local users sign in with a form, not a redirect")
	}
}
