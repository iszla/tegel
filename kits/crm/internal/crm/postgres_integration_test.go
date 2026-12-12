//go:build integration

package crm_test

import (
	"testing"

	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

// TestPostgres runs every query on Postgres.
func TestPostgres(t *testing.T) {
	app := tegeltest.New(t, settings(t, "TEGEL_DB_URL="+containers.Postgres(t)))
	startOn(t, app, postgres.New(app)).every()
}

func TestAutomationsOnPostgres(t *testing.T) {
	app := tegeltest.New(t, settings(t, "TEGEL_DB_URL="+containers.Postgres(t)))
	startOn(t, app, postgres.New(app)).automate()
}

func BenchmarkPostgres(b *testing.B) {
	app := tegeltest.New(b, settings(b, "TEGEL_DB_URL="+containers.Postgres(b)))
	startOn(b, app, postgres.New(app)).measure(b)
}
