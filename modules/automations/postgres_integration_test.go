//go:build integration

package automations_test

import (
	"testing"

	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

// TestPostgres runs every query on Postgres.
func TestPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	setupWith(t, app, postgres.New(app)).everything()
}
