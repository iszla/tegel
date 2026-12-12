//go:build integration

package authz_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/tenant"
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

// Two owners revoking each other at once must not both succeed: on
// READ COMMITTED each would otherwise see the other still owning.
func TestPostgresConcurrentOwnerRemovalsKeepAnOwner(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	d := postgres.New(app)
	migrate.New(app, d, migrate.MustMerge(authz.Migrations))
	az := authz.New(app, d)
	tegeltest.Start(t, app)

	for round := range 20 {
		ctx := tenant.With(context.Background(), fmt.Sprintf("t%d", round))
		for _, u := range []string{"olle", "anna"} {
			must(t, az.AddMember(ctx, u))
			must(t, az.Grant(ctx, "user:"+u, authz.Owner, authz.All))
		}
		var wg sync.WaitGroup
		start := make(chan struct{})
		for _, u := range []string{"olle", "anna"} {
			wg.Go(func() {
				<-start
				_ = az.Revoke(ctx, "user:"+u, authz.Owner, authz.All)
			})
		}
		close(start)
		wg.Wait()
		if grants, err := az.Grants(ctx, authz.GrantFilter{Role: authz.Owner}); err != nil || len(grants) == 0 {
			t.Fatalf("round %d: no owner left: %v", round, err)
		}
	}
}

// A browser's first requests arrive together: the user joins once, and all
// of them succeed.
func TestAutoJoinConcurrentlyOnPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t), "TEGEL_AUTHZ_AUTO_JOIN_TENANTS=acme"))
	d := postgres.New(app)
	migrate.New(app, d, migrate.MustMerge(authz.Migrations))
	app.Use(tenantFromHeader)
	auth.New(app, bearer{})
	az := authz.New(app, d)
	app.Routes(func(r chi.Router) {
		r.Get("/", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	})
	srv := tegeltest.Start(t, app)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			req := srv.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", "Bearer anna")
			req.Header.Set("X-Tenant", "acme")
			if res := srv.Do(req); res.Status != http.StatusNoContent {
				t.Errorf("%d %s", res.Status, res.Body)
			}
		})
	}
	wg.Wait()
	if members, err := az.Members(acme); err != nil || !slices.Equal(members, []string{"anna"}) {
		t.Fatalf("members %v %v", members, err)
	}
}
