package tenanttest_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/tenant"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/tegeltest"
)

func sqliteDB(t *testing.T) *db.DB {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "app.db")))
	d := sqlite.New(app)
	tegeltest.Start(t, app)
	return d
}

const schema = `
CREATE TABLE posts (id INTEGER PRIMARY KEY, tenant_id TEXT NOT NULL, slug TEXT NOT NULL, title TEXT NOT NULL);
CREATE UNIQUE INDEX posts_slug ON posts (tenant_id, slug);
CREATE INDEX posts_title ON posts (title);
CREATE TABLE tags (tenant_id TEXT NOT NULL, name TEXT NOT NULL, UNIQUE (tenant_id, name));
CREATE TABLE no_tenant (id INTEGER PRIMARY KEY, name TEXT);
CREATE TABLE nullable_tenant (id INTEGER PRIMARY KEY, tenant_id TEXT);
CREATE TABLE global_unique (id INTEGER PRIMARY KEY, tenant_id TEXT NOT NULL, slug TEXT NOT NULL UNIQUE);
CREATE TABLE global_index (id INTEGER PRIMARY KEY, tenant_id TEXT NOT NULL, slug TEXT NOT NULL);
CREATE UNIQUE INDEX global_index_slug ON global_index (slug);
`

func TestCheckSchema(t *testing.T) {
	d := sqliteDB(t)
	ctx := t.Context()
	if _, err := d.ExecContext(ctx, schema); err != nil {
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
		"missing":         "no tenant_id column",
	} {
		err := tenanttest.CheckSchema(ctx, d, table)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), table) {
			t.Errorf("%s: want %q, got %v", table, want, err)
		}
	}
}

func TestCheckIsolation(t *testing.T) {
	d := sqliteDB(t)
	ctx := t.Context()
	if _, err := d.ExecContext(ctx, schema); err != nil {
		t.Fatal(err)
	}
	seed := func(ctx context.Context) error {
		_, err := d.ExecContext(ctx, `INSERT OR IGNORE INTO posts (tenant_id, slug, title) VALUES (?, 'hello', 'Hello')`, tenant.From(ctx))
		return err
	}
	count := func(query string) tenanttest.Probe {
		return func(ctx context.Context) (bool, error) {
			var n int
			err := d.QueryRowContext(ctx, query, tenant.From(ctx)).Scan(&n)
			return n > 0, err
		}
	}
	good := count(`SELECT COUNT(*) FROM posts WHERE tenant_id = ? AND slug = 'hello'`)
	leaky := count(`SELECT COUNT(*) FROM posts WHERE slug = 'hello' OR ? = ''`)
	blind := count(`SELECT COUNT(*) FROM posts WHERE tenant_id = ? AND slug = 'other'`)

	if err := tenanttest.CheckIsolation(ctx, seed, map[string]tenanttest.Probe{"by slug": good}); err != nil {
		t.Fatalf("isolated probe: %v", err)
	}
	if err := tenanttest.CheckIsolation(ctx, seed, map[string]tenanttest.Probe{"leaky": leaky}); err == nil || !strings.Contains(err.Error(), "leaky") || !strings.Contains(err.Error(), "other tenant") {
		t.Fatalf("leaky probe: %v", err)
	}
	if err := tenanttest.CheckIsolation(ctx, seed, map[string]tenanttest.Probe{"blind": blind}); err == nil || !strings.Contains(err.Error(), "own tenant") {
		t.Fatalf("a probe that finds nothing proves nothing: %v", err)
	}
}

func TestTenantContexts(t *testing.T) {
	a, b := tenanttest.A(t.Context()), tenanttest.B(t.Context())
	if tenant.From(a) == tenant.From(b) {
		t.Fatal("A and B must differ")
	}
}
