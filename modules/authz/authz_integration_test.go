//go:build integration

package authz_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t), "TEGEL_AUTHZ_BOOTSTRAP_ROLE=admin", "TEGEL_AUTHZ_BOOTSTRAP_TENANTS=acme"))
	d := postgres.New(app)
	migrate.New(app, d, migrate.MustMerge(authz.Migrations))
	az := authz.New(app, d)
	tegeltest.Start(t, app)

	// Bootstrap through a principal, outside HTTP.
	root := auth.WithPrincipal(acme, &auth.Principal{Subject: "root", Roles: []string{"admin"}})
	if ok, err := az.Can(root, "anything", "project:be"); err != nil || !ok {
		t.Fatalf("bootstrap: %v %v", ok, err)
	}

	must(t, az.PutRole(acme, dev))
	must(t, az.PutRole(acme, viewer))
	must(t, az.AddMember(acme, "anna"))
	g, err := az.CreateGroup(acme, "Backend")
	must(t, err)
	must(t, az.AddToGroup(acme, g.ID, "anna"))
	must(t, az.Grant(acme, "group:"+g.ID, "developer", "project:be"))
	must(t, az.Grant(acme, authz.Everyone, "viewer", "project:pub"))

	scopes, all, err := az.For("acme", "user:anna").Scopes(context.Background(), "task.view")
	if err != nil || all || !slices.Equal(scopes, []string{"project:be", "project:pub"}) {
		t.Fatalf("scopes %v %v %v", scopes, all, err)
	}
	if ok, _ := az.For("acme", "user:anna").Can(context.Background(), "task.edit", "project:pub"); ok {
		t.Fatal("viewer can edit")
	}
	if err := az.Revoke(acme, "user:root", authz.Owner, authz.All); !errors.Is(err, authz.ErrLastOwner) {
		t.Fatalf("last owner: %v", err)
	}
	if roles, err := az.Roles(acme); err != nil || len(roles) != 2 || !slices.Equal(roles[0].Permissions, []string{"task.edit", "task.view"}) {
		t.Fatalf("roles %+v %v", roles, err)
	}
	if ok, _ := az.For("globex", "user:anna").Can(context.Background(), "task.view", "project:pub"); ok {
		t.Fatal("tenant leak")
	}
}
