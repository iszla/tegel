//go:build integration

package session_test

import (
	"testing"

	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/modules/session"
	"github.com/iszla/tegel/modules/session/sessiontest"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestSQLStoreOnPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	d := postgres.New(app)
	migrate.New(app, d, migrate.MustMerge(session.Migrations))
	store := session.NewSQLStore(d)
	session.New(app, session.WithStore(store))
	tegeltest.Start(t, app)
	sessiontest.Run(t, store)
}
