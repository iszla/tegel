//go:build integration

package postgres_test

import (
	"context"
	"database/sql"
	"net/http"
	"testing"

	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestConnectsQueriesAndReportsHealth(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	pg := postgres.New(app)
	srv := tegeltest.Start(t, app)
	ctx := context.Background()

	if pg.Dialect() != db.Postgres {
		t.Fatalf("dialect %q", pg.Dialect())
	}
	if _, err := pg.ExecContext(ctx, "CREATE TABLE todo (id serial PRIMARY KEY, title text NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	err := pg.Tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO todo (title) VALUES ($1), ($2)", "milk", "bread")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pg.QueryRowContext(ctx, "SELECT count(*) FROM todo").Scan(&n); err != nil || n != 2 {
		t.Fatalf("n %d err %v", n, err)
	}
	if res := srv.GetManagement("/health/ready"); res.Status != http.StatusOK {
		t.Fatalf("health %+v", res)
	}
	if pg.SQL().Stats().MaxOpenConnections != 10 {
		t.Fatalf("pool defaults not applied: %+v", pg.SQL().Stats())
	}
}

func TestUnreachableDatabaseFailsAfterConnectTimeout(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv(
		"TEGEL_DB_URL=postgres://x:y@127.0.0.1:1/none?sslmode=disable&connect_timeout=1",
		"TEGEL_DB_CONNECT_TIMEOUT=500ms",
	))
	postgres.New(app)
	if err := app.Start(context.Background()); err == nil {
		t.Fatal("expected connect error")
	}
}
