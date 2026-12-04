//go:build integration

package tenanttest_test

import (
	"strings"
	"testing"

	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestCheckSchemaPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	d := postgres.New(app)
	tegeltest.Start(t, app)
	ctx := t.Context()
	pg := strings.NewReplacer("INTEGER PRIMARY KEY", "BIGSERIAL PRIMARY KEY").Replace(schema)
	if _, err := d.ExecContext(ctx, pg); err != nil {
		t.Fatal(err)
	}
	if err := tenanttest.CheckSchema(ctx, d, "posts", "tags"); err != nil {
		t.Fatalf("good tables: %v", err)
	}
	for table, want := range map[string]string{
		"no_tenant":       "no tenant_id column",
		"nullable_tenant": "tenant_id must be NOT NULL",
		"global_unique":   "does not include tenant_id",
		"global_index":    "global_index_slug",
	} {
		err := tenanttest.CheckSchema(ctx, d, table)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", table, want, err)
		}
	}
}
