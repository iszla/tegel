//go:build integration

package migrate_test

import (
	"context"
	"sync"
	"testing"

	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestPostgresConcurrentMigratorsApplyEachMigrationOnce(t *testing.T) {
	dsn := containers.Postgres(t)
	fsys := base()
	fsys["V2__add_done.sql"] = file("ALTER TABLE todo ADD COLUMN done INTEGER NOT NULL DEFAULT 0; SELECT pg_sleep(0.2);")
	fsys["R__open_todos.sql"] = file("CREATE OR REPLACE VIEW open_todos AS SELECT * FROM todo WHERE done = 0;")

	var wg sync.WaitGroup
	errs := make(chan error, 3)
	for range 3 {
		app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+dsn))
		migrate.New(app, postgres.New(app), fsys)
		wg.Go(func() {
			err := app.Start(context.Background())
			if err == nil {
				t.Cleanup(func() { _ = app.Stop(context.Background()) })
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+dsn))
	d := postgres.New(app)
	tegeltest.Start(t, app)
	eq(t, history(t, d), "1|create todo|SQL", "2|add done|SQL", "|open todos|SQL")
}

func TestPostgresBaselineVersionOnlyForExistingSchema(t *testing.T) {
	dsn := containers.Postgres(t)
	fsys := base()
	delete(fsys, "R__open_todos.sql")
	deploy := func(env ...string) {
		t.Helper()
		app := tegeltest.New(t, tegeltest.WithEnv(append([]string{"TEGEL_DB_URL=" + dsn}, env...)...))
		migrate.New(app, postgres.New(app), fsys)
		tegeltest.Start(t, app)
	}
	// Empty schema: every migration runs despite baseline_version.
	deploy("TEGEL_MIGRATE_BASELINE_VERSION=2", "TEGEL_MIGRATE_TABLE=first_history")
	// Existing tables, new history table: baselined.
	deploy("TEGEL_MIGRATE_BASELINE_VERSION=2")
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+dsn))
	d := postgres.New(app)
	tegeltest.Start(t, app)
	eq(t, history(t, d), "2|<< Baseline >>|BASELINE")
}
