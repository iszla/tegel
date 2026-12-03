package sql_test

import (
	"context"
	"strings"
	"testing"

	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/messaging"
	msgsql "github.com/iszla/tegel/modules/messaging/sql"
	"github.com/iszla/tegel/tegeltest"
)

func TestSQLiteIsRejected(t *testing.T) {
	app := tegeltest.New(t)
	db := sqlite.New(app, sqlite.WithPath(sqlite.Memory))
	bus := messaging.New(app, msgsql.New(app, db))
	msgsql.NewOutbox(app, db, bus)
	err := app.Start(context.Background())
	if err == nil || strings.Count(err.Error(), "Postgres") != 2 {
		t.Fatalf("err %v", err)
	}
}

func TestInvalidConfig(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_MESSAGING_SQL_POLL_INTERVAL=0s"))
	db := sqlite.New(app, sqlite.WithPath(sqlite.Memory))
	msgsql.New(app, db)
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "poll_interval") {
		t.Fatalf("err %v", err)
	}
}
