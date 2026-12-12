//go:build integration

package oidc_test

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/auth/oidc"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestUsersOnPostgres(t *testing.T) {
	open := func(a *core.App) *db.DB { return postgres.New(a) }
	a, users := setupUsersOn(t, open, "TEGEL_DB_URL="+containers.Postgres(t))
	ctx := context.Background()
	a.idp.claim("preferred_username", "asa_o")
	for _, name := range []string{"Åsa", "Åsa Öberg"} { // the second sign-in updates
		a.idp.claim("name", name)
		a.login(t, "/auth/login")
	}
	for q, want := range map[string]int{"öBERG": 1, "asa_": 1, "a%o": 0, "": 1} {
		if found, err := users.SearchPeople(ctx, q, 5); err != nil || len(found) != want {
			t.Errorf("%q: %+v, %v", q, found, err)
		}
	}
	if got, err := users.People(ctx, []string{"u-1", "ghost"}); err != nil || len(got) != 1 || got["u-1"].Name != "Åsa Öberg" {
		t.Fatalf("people: %+v, %v", got, err)
	}
	if all, err := users.Users(ctx); err != nil || len(all) != 1 {
		t.Fatalf("users: %+v, %v", all, err)
	}

	tok := a.idp.sign(map[string]any{"aud": "shop", "sub": "u-1", "events": none{
		evLogout: none{}, evDisabled: none{}, evClaims: none{"claims": none{"realm_access": none{"roles": []string{"editor"}}}},
	}})
	b := &bcApp{app: a}
	if status, _ := b.send(t, tok); status != http.StatusOK {
		t.Fatalf("back-channel logout: %d", status)
	}
	if u, err := users.Get(ctx, "u-1"); err != nil || u.Status != oidc.StatusDisabled || !slices.Equal(u.Roles, []string{"editor"}) {
		t.Fatalf("%+v %v", u, err)
	}
}
