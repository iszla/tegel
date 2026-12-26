package authz_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
)

// Checks through In(tx) read on the caller's transaction. Through the
// pool, each caller would hold one connection and wait for a second, so
// more concurrent callers than connections would stall until their
// deadline.
func TestChecksInATransactionNeedNoSecondConnection(t *testing.T) {
	const pool, callers = 2, 8
	app := tegeltest.New(t, tegeltest.WithEnv(fmt.Sprintf("TEGEL_DB_POOL_MAX_OPEN_CONNS=%d", pool)))
	database := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/a.db"))
	migrate.New(app, database, migrate.MustMerge(authz.Migrations))
	az := authz.New(app, database)
	tegeltest.Start(t, app)
	must(t, az.PutRole(acme, viewer))
	must(t, az.AddMember(acme, "anna"))
	must(t, az.Grant(acme, "user:anna", "viewer", "project:be"))
	must(t, az.Grant(acme, "app:ci", "viewer", authz.All))

	ctx, cancel := context.WithTimeout(acme, 3*time.Second)
	defer cancel()
	anna := auth.WithPrincipal(ctx, &auth.Principal{Subject: "anna"})
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			errs <- database.Tx(ctx, func(tx *sql.Tx) error {
				checks := az.In(tx)
				if ok, err := checks.For("acme", "user:anna").Can(ctx, "task.view", "project:be"); err != nil || !ok {
					return fmt.Errorf("For: %v %w", ok, err)
				}
				if ok, err := checks.For("acme", "app:ci").Can(ctx, "task.view", "project:x"); err != nil || !ok {
					return fmt.Errorf("For app: %v %w", ok, err)
				}
				if ok, err := checks.Can(anna, "task.edit", "project:be"); err != nil || ok {
					return fmt.Errorf("Can: %v %w", ok, err)
				}
				if scopes, all, err := checks.Scopes(anna, "task.view"); err != nil || all || !slices.Equal(scopes, []string{"project:be"}) {
					return fmt.Errorf("Scopes: %v %v %w", scopes, all, err)
				}
				return nil
			})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestChecksInATransactionUseCtxLikeCan(t *testing.T) {
	e := setup(t)
	must(t, e.db.Tx(acme, func(tx *sql.Tx) error {
		if _, err := e.az.In(tx).Can(context.Background(), "task.view", "project:be"); !errors.Is(err, authz.ErrNoTenant) {
			t.Errorf("without a tenant: %v", err)
		}
		if ok, err := e.az.In(tx).Can(acme, "task.view", "project:be"); ok || err != nil {
			t.Errorf("without a principal: %v %v", ok, err)
		}
		return nil
	}))
}

// SubjectCan reads through what it is given, so it sees what a transaction
// has written so far.
func TestSubjectCan(t *testing.T) {
	e := setup(t)
	must(t, e.az.PutRole(acme, viewer))
	must(t, e.az.AddMember(acme, "anna"))
	view := e.az.SubjectCan("task.view")
	can := func(q authz.Querier, subject string) bool {
		t.Helper()
		ok, err := view(acme, q, subject, "project:be")
		must(t, err)
		return ok
	}
	if can(e.db, "user:anna") {
		t.Error("without a grant")
	}
	must(t, e.db.Tx(acme, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO tegel_authz_grants (tenant_id, subject, role_id, scope) VALUES ('acme', 'user:anna', 'viewer', 'project:be')`); err != nil {
			return err
		}
		if !can(tx, "user:anna") {
			t.Error("not read through the transaction")
		}
		return nil
	}))
	if !can(e.db, "user:anna") || can(e.db, "user:bo") {
		t.Error("anna has the grant, bo doesn't")
	}
}
