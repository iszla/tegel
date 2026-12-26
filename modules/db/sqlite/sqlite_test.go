package sqlite_test

import (
	"context"
	"database/sql"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/tegeltest"
)

func start(t *testing.T, env ...string) (*db.DB, *tegeltest.Server) {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(env...))
	d := sqlite.New(app)
	return d, tegeltest.Start(t, app)
}

func TestOpensFileCreatesDirectoryAndAppliesPragmas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "dir", "app.db")
	d, srv := start(t, "TEGEL_DB_PATH="+path)
	ctx := context.Background()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("db file: %v", err)
	}
	for pragma, want := range map[string]string{"journal_mode": "wal", "foreign_keys": "1", "busy_timeout": "5000", "synchronous": "1"} {
		var got string
		if err := d.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q (%v), want %q", pragma, got, err, want)
		}
	}
	if d.Dialect() != db.SQLite {
		t.Fatalf("dialect %q", d.Dialect())
	}
	if res := srv.GetManagement("/health/ready"); res.Status != http.StatusOK {
		t.Fatalf("health %+v", res)
	}
}

func TestReadWriteAndTransactions(t *testing.T) {
	d, _ := start(t, "TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "rw.db"))
	ctx := context.Background()
	if _, err := d.ExecContext(ctx, "CREATE TABLE todo (id INTEGER PRIMARY KEY, title TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	err := d.Tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO todo (title) VALUES (?)", "milk")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.QueryRowContext(ctx, "SELECT count(*) FROM todo").Scan(&n); err != nil || n != 1 {
		t.Fatalf("n %d err %v", n, err)
	}
}

func TestConcurrentWritersDoNotFailWithBusy(t *testing.T) {
	d, _ := start(t, "TEGEL_DB_PATH="+filepath.Join(t.TempDir(), "busy.db"))
	ctx := context.Background()
	if _, err := d.ExecContext(ctx, "CREATE TABLE c (n INTEGER)"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for range 20 {
		wg.Go(func() {
			errs <- d.Tx(ctx, func(tx *sql.Tx) error {
				var n int
				if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM c").Scan(&n); err != nil {
					return err
				}
				_, err := tx.ExecContext(ctx, "INSERT INTO c VALUES (?)", n)
				return err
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

func TestInMemoryDatabaseIsSharedAcrossQueries(t *testing.T) {
	d, _ := start(t, "TEGEL_DB_PATH=:memory:")
	ctx := context.Background()
	if _, err := d.ExecContext(ctx, "CREATE TABLE m (x INTEGER)"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if _, err := d.ExecContext(ctx, "INSERT INTO m VALUES (1)"); err != nil {
			t.Fatal(err)
		}
	}
	if d.SQL().Stats().MaxOpenConnections != 1 {
		t.Fatalf("in-memory must use a single connection")
	}
}

func TestSectionOptionForASecondDatabase(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_CACHE_DB_PATH="+filepath.Join(t.TempDir(), "cache.db")))
	main := sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "main.db")))
	cache := sqlite.New(app, sqlite.WithSection("cache_db"))
	srv := tegeltest.Start(t, app)
	if main.Name() != "db" || cache.Name() != "cache_db" {
		t.Fatalf("names %q %q", main.Name(), cache.Name())
	}
	if res := srv.GetManagement("/health/ready"); !strings.Contains(res.Body, `"cache_db":{"status":"up"}`) {
		t.Fatalf("health %s", res.Body)
	}
}

func TestInvalidJournalModeIsAConfigError(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_JOURNAL_MODE=sideways"))
	sqlite.New(app)
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "journal_mode") {
		t.Fatalf("err = %v", err)
	}
}

// storedTimes writes ts with time_format set and returns the stored text.
func storedTimes(t *testing.T, format string, ts ...time.Time) []string {
	t.Helper()
	env := []string{"TEGEL_DB_PATH=" + filepath.Join(t.TempDir(), "t.db")}
	if format != "" {
		env = append(env, "TEGEL_DB_TIME_FORMAT="+format)
	}
	d, _ := start(t, env...)
	ctx := context.Background()
	if _, err := d.ExecContext(ctx, "CREATE TABLE x (n INTEGER, at DATETIME)"); err != nil {
		t.Fatal(err)
	}
	stmt, err := d.PrepareContext(ctx, "INSERT INTO x VALUES (?, ?)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stmt.Close() }()
	for i, v := range ts {
		if i%2 == 0 { // both paths: direct and prepared
			_, err = d.ExecContext(ctx, "INSERT INTO x VALUES (?, ?)", i, v)
		} else {
			_, err = stmt.ExecContext(ctx, i, v)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	var out []string
	rows, err := d.QueryContext(ctx, "SELECT CAST(at AS TEXT) FROM x ORDER BY n")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	// Reading back as time.Time works whatever the format.
	var back time.Time
	if err := d.QueryRowContext(ctx, "SELECT at FROM x WHERE n = 0").Scan(&back); err != nil || !back.Equal(ts[0]) {
		t.Fatalf("read back %v (%v), want %v", back, err, ts[0])
	}
	return out
}

func TestTimeFormat(t *testing.T) {
	utc := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	cet := time.Date(2026, 11, 1, 11, 0, 0, 500, time.FixedZone("CET", 3600))
	for format, want := range map[string][]string{
		"":        {"2026-11-01 10:00:00 +0000 UTC", "2026-11-01 11:00:00.0000005 +0100 CET"},
		"sqlite":  {"2026-11-01 10:00:00+00:00", "2026-11-01 11:00:00.0000005+01:00"},
		"rfc3339": {"2026-11-01T10:00:00Z", "2026-11-01T11:00:00.0000005+01:00"},
	} {
		if got := storedTimes(t, format, utc, cet); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("time_format %q: %q, want %q", format, got, want)
		}
	}
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_TIME_FORMAT=iso"))
	sqlite.New(app)
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "time_format") {
		t.Fatalf("invalid time_format: %v", err)
	}
}

func TestCheckTables(t *testing.T) {
	app := tegeltest.New(t)
	d := sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "app.db")))
	tegeltest.Start(t, app)
	ctx := context.Background()
	if _, err := d.ExecContext(ctx, `CREATE TABLE tegel_audit (id TEXT PRIMARY KEY, action TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := d.CheckTables(ctx, "audit", map[string][]string{"tegel_audit": {"id", "action"}}); err != nil {
		t.Fatalf("complete schema: %v", err)
	}
	err := d.CheckTables(ctx, "audit", map[string][]string{
		"tegel_audit":       {"id", "action", "tenant_id", "actor"},
		"tegel_audit_other": {"id"},
	})
	for _, want := range []string{
		"audit:",
		"tegel_audit lacks columns actor, tenant_id",
		"table tegel_audit_other is missing",
		"tegel migrations audit",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}
