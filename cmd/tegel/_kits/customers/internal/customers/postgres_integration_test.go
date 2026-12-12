//go:build integration

package customers_test

import (
	"testing"

	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

// TestPostgres runs every query on Postgres.
func TestPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t), "TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS="+a+","+b))
	startOn(t, app, postgres.New(app)).every()
}

func BenchmarkPostgres(bench *testing.B) {
	app := tegeltest.New(bench, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(bench), "TEGEL_TENANT_MODE=path", "TEGEL_TENANT_TENANTS="+a+","+b))
	startOn(bench, app, postgres.New(app)).measure(bench)
}
