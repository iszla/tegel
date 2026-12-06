package migrate_test

import (
	"bytes"
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

func base() fstest.MapFS {
	return fstest.MapFS{
		"V1__create_todo.sql": file("CREATE TABLE todo (id INTEGER PRIMARY KEY, title TEXT NOT NULL);"),
		"V2__add_done.sql":    file("ALTER TABLE todo ADD COLUMN done INTEGER NOT NULL DEFAULT 0;\nCREATE INDEX todo_done ON todo (done);"),
		"R__open_todos.sql":   file("DROP VIEW IF EXISTS open_todos; CREATE VIEW open_todos AS SELECT * FROM todo WHERE done = 0;"),
		"README.md":           file("ignored: not a .sql file"),
	}
}

// env is a database file shared across the app instances of one test, so
// each "deploy" sees what earlier ones applied.
type env struct {
	t    *testing.T
	path string
}

func newEnv(t *testing.T) env { return env{t: t, path: filepath.Join(t.TempDir(), "app.db")} }

func (e env) app(extra []string, opts ...tegeltest.Option) *core.App {
	e.t.Helper()
	opts = append(opts, tegeltest.WithEnv(append([]string{"TEGEL_DB_PATH=" + e.path}, extra...)...))
	return tegeltest.New(e.t, opts...)
}

// deploy starts an app with fsys and returns the db and the start error.
func (e env) deploy(fsys fs.FS, extra ...string) (*db.DB, error) {
	e.t.Helper()
	app := e.app(extra)
	d := sqlite.New(app)
	migrate.New(app, d, fsys)
	err := app.Start(context.Background())
	if err == nil {
		e.t.Cleanup(func() { _ = app.Stop(context.Background()) })
	}
	return d, err
}

func (e env) mustDeploy(fsys fs.FS, extra ...string) *db.DB {
	e.t.Helper()
	d, err := e.deploy(fsys, extra...)
	if err != nil {
		e.t.Fatalf("deploy: %v", err)
	}
	return d
}

func history(t *testing.T, d *db.DB) []string {
	t.Helper()
	rows, err := d.QueryContext(context.Background(),
		"SELECT COALESCE(version, ''), description, type, success FROM schema_history ORDER BY installed_rank")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v, desc, typ string
		var ok bool
		if err := rows.Scan(&v, &desc, &typ, &ok); err != nil {
			t.Fatal(err)
		}
		out = append(out, v+"|"+desc+"|"+typ)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func eq(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAppliesVersionedInOrderThenRepeatables(t *testing.T) {
	e := newEnv(t)
	d := e.mustDeploy(base())
	eq(t, history(t, d),
		"1|create todo|SQL",
		"2|add done|SQL",
		"|open todos|SQL",
	)
	if _, err := d.ExecContext(context.Background(), "INSERT INTO todo (title) VALUES ('x')"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.QueryRowContext(context.Background(), "SELECT count(*) FROM open_todos").Scan(&n); err != nil || n != 1 {
		t.Fatalf("view: %d %v", n, err)
	}
}

func TestRedeployAppliesOnlyNewAndChangedRepeatables(t *testing.T) {
	e := newEnv(t)
	e.mustDeploy(base())

	again := e.mustDeploy(base())
	if len(history(t, again)) != 3 {
		t.Fatalf("redeploy applied something: %v", history(t, again))
	}

	next := base()
	next["V3__add_due.sql"] = file("ALTER TABLE todo ADD COLUMN due TEXT;")
	next["R__open_todos.sql"] = file("DROP VIEW IF EXISTS open_todos; CREATE VIEW open_todos AS SELECT id, title FROM todo WHERE done = 0;")
	d := e.mustDeploy(next)
	eq(t, history(t, d),
		"1|create todo|SQL",
		"2|add done|SQL",
		"|open todos|SQL",
		"3|add due|SQL",
		"|open todos|SQL",
	)
}

func TestEditedAppliedMigrationFailsValidation(t *testing.T) {
	e := newEnv(t)
	e.mustDeploy(base())
	changed := base()
	changed["V1__create_todo.sql"] = file("CREATE TABLE todo (id INTEGER PRIMARY KEY, title TEXT);")
	_, err := e.deploy(changed)
	if err == nil || !strings.Contains(err.Error(), "V1__create_todo.sql") || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("err = %v", err)
	}
}

func TestLineEndingsDoNotChangeChecksums(t *testing.T) {
	e := newEnv(t)
	e.mustDeploy(base())
	crlf := base()
	crlf["V2__add_done.sql"] = file("ALTER TABLE todo ADD COLUMN done INTEGER NOT NULL DEFAULT 0;\r\nCREATE INDEX todo_done ON todo (done);")
	if _, err := e.deploy(crlf); err != nil {
		t.Fatal(err)
	}
}

func TestMissingAppliedMigrationFails(t *testing.T) {
	e := newEnv(t)
	e.mustDeploy(base())
	missing := base()
	delete(missing, "V2__add_done.sql")
	if _, err := e.deploy(missing); err == nil || !strings.Contains(err.Error(), "2") || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("err = %v", err)
	}
}

func TestOutOfOrderIsRejectedUnlessEnabled(t *testing.T) {
	e := newEnv(t)
	first := base()
	first["V3__three.sql"] = file("CREATE TABLE three (x INTEGER);")
	delete(first, "V2__add_done.sql")
	delete(first, "R__open_todos.sql")
	e.mustDeploy(first)

	late := base()
	late["V3__three.sql"] = first["V3__three.sql"]
	delete(late, "R__open_todos.sql")
	if _, err := e.deploy(late); err == nil || !strings.Contains(err.Error(), "out_of_order") {
		t.Fatalf("err = %v", err)
	}
	d := e.mustDeploy(late, "TEGEL_MIGRATE_OUT_OF_ORDER=true")
	eq(t, history(t, d), "1|create todo|SQL", "3|three|SQL", "2|add done|SQL")
}

func TestFailedMigrationIsRolledBackAndNotRecorded(t *testing.T) {
	e := newEnv(t)
	broken := base()
	broken["V2__add_done.sql"] = file("CREATE TABLE half (x INTEGER); THIS IS NOT SQL;")
	delete(broken, "R__open_todos.sql")
	_, err := e.deploy(broken)
	if err == nil || !strings.Contains(err.Error(), "V2__add_done.sql") {
		t.Fatalf("err = %v", err)
	}
	d := e.mustDeploy(fstest.MapFS{"V1__create_todo.sql": base()["V1__create_todo.sql"]})
	eq(t, history(t, d), "1|create todo|SQL")
	var n int
	_ = d.QueryRowContext(context.Background(), "SELECT count(*) FROM sqlite_master WHERE name = 'half'").Scan(&n)
	if n != 0 {
		t.Fatal("partial migration was not rolled back")
	}
}

func TestBaselineSkipsOlderVersions(t *testing.T) {
	e := newEnv(t)
	// An existing database, built by something other than this migrator.
	e.mustDeploy(fstest.MapFS{"V1__legacy.sql": file("CREATE TABLE todo (id INTEGER PRIMARY KEY);")}, "TEGEL_MIGRATE_TABLE=legacy_history")
	fsys := base()
	fsys["V3__add_due.sql"] = file("CREATE TABLE due (x INTEGER);")
	delete(fsys, "R__open_todos.sql")
	d := e.mustDeploy(fsys, "TEGEL_MIGRATE_BASELINE_VERSION=2")
	eq(t, history(t, d), "2|<< Baseline >>|BASELINE", "3|add due|SQL")
}

// Like Flyway's baselineOnMigrate: a new, empty database gets every
// migration, so the same config serves old and new installs.
func TestBaselineVersionIgnoredOnEmptyDatabase(t *testing.T) {
	e := newEnv(t)
	fsys := base()
	delete(fsys, "R__open_todos.sql")
	d := e.mustDeploy(fsys, "TEGEL_MIGRATE_BASELINE_VERSION=2")
	eq(t, history(t, d), "1|create todo|SQL", "2|add done|SQL")
}

func TestInvalidAndDuplicateFileNames(t *testing.T) {
	for name, fsys := range map[string]fstest.MapFS{
		"v1_lowercase.sql": {"v1_lowercase.sql": file("SELECT 1;")},
		"V1__a.sql":        {"V1__a.sql": file("SELECT 1;"), "V1_0__b.sql": file("SELECT 2;")},
		"V1_no_double.sql": {"V1_no_double.sql": file("SELECT 1;")},
	} {
		_, err := newEnv(t).deploy(fsys)
		if err == nil || !strings.Contains(err.Error(), name) && !strings.Contains(err.Error(), "duplicate") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestNestedDirectoriesAndDottedVersions(t *testing.T) {
	d := newEnv(t).mustDeploy(fstest.MapFS{
		"2026/V1.1__second.sql": file("CREATE TABLE b (x INTEGER);"),
		"2026/V1__first.sql":    file("CREATE TABLE a (x INTEGER);"),
		"V1_10__tenth.sql":      file("CREATE TABLE c (x INTEGER);"),
		"V1_2__third.sql":       file("CREATE TABLE d (x INTEGER);"),
	})
	eq(t, history(t, d), "1|first|SQL", "1.1|second|SQL", "1.2|third|SQL", "1.10|tenth|SQL")
}

func run(t *testing.T, e env, fsys fstest.MapFS, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	app := e.app([]string{"TEGEL_MIGRATE_ON_START=false"}, tegeltest.WithCoreOptions(core.WithArgs(args), core.WithStdout(&out)))
	migrate.New(app, sqlite.New(app), fsys)
	err := app.RunContext(context.Background())
	return out.String(), err
}

func TestCommands(t *testing.T) {
	e := newEnv(t)
	out, err := run(t, e, base(), "migrate", "info")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"VERSION", "STATE", "create todo", "Pending"} {
		if !strings.Contains(out, want) {
			t.Fatalf("info missing %q:\n%s", want, out)
		}
	}

	if out, err = run(t, e, base(), "migrate"); err != nil || !strings.Contains(out, "applied 3") {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	out, err = run(t, e, base(), "migrate", "info")
	if err != nil || strings.Contains(out, "Pending") || !strings.Contains(out, "Success") {
		t.Fatalf("info after: %v\n%s", err, out)
	}
	if _, err = run(t, e, base(), "migrate", "validate"); err != nil {
		t.Fatal(err)
	}
	changed := base()
	changed["V1__create_todo.sql"] = file("-- edited\n" + string(base()["V1__create_todo.sql"].Data))
	if _, err = run(t, e, changed, "migrate", "validate"); err == nil {
		t.Fatal("validate should fail")
	}
	if _, err = run(t, e, base(), "migrate", "bogus"); err == nil {
		t.Fatal("unknown subcommand should fail")
	}
}

func TestInfoCommandDoesNotApplyEvenWithOnStart(t *testing.T) {
	e := newEnv(t)
	var out bytes.Buffer
	app := e.app(nil, tegeltest.WithCoreOptions(core.WithArgs([]string{"migrate", "info"}), core.WithStdout(&out)))
	migrate.New(app, sqlite.New(app), base())
	if err := app.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Pending") {
		t.Fatalf("info applied migrations:\n%s", out.String())
	}
}

func TestBaselineCommand(t *testing.T) {
	e := newEnv(t)
	if _, err := run(t, e, base(), "migrate", "baseline", "2"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, e, base(), "migrate", "baseline", "3"); err == nil {
		t.Fatal("baseline on a non-empty history must fail")
	}
	out, err := run(t, e, base(), "migrate", "info")
	if err != nil || !strings.Contains(out, "Baseline") || !strings.Contains(out, "Below baseline") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestInvalidTableName(t *testing.T) {
	_, err := newEnv(t).deploy(base(), "TEGEL_MIGRATE_TABLE=x; DROP TABLE y")
	if err == nil || !strings.Contains(err.Error(), "table") {
		t.Fatalf("err = %v", err)
	}
}

func TestCodeOptions(t *testing.T) {
	e := newEnv(t)
	app := e.app(nil)
	d := sqlite.New(app)
	m := migrate.New(app, d, base(), migrate.WithOnStart(false), migrate.WithTable("flyway_history"))
	tegeltest.Start(t, app)
	ctx := context.Background()
	var n int
	if err := d.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE name = 'todo'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("on_start=false still migrated: %d %v", n, err)
	}
	if applied, err := m.Migrate(ctx); err != nil || applied != 3 {
		t.Fatalf("applied %d err %v", applied, err)
	}
	if err := d.QueryRowContext(ctx, "SELECT count(*) FROM flyway_history").Scan(&n); err != nil || n != 3 {
		t.Fatalf("history rows %d err %v", n, err)
	}
}

// The migrate commands start only the hooks up to migrate's own: modules
// constructed after it check for tables those commands are about to create.
func TestMigrateCommandsSkipLaterHooks(t *testing.T) {
	for _, args := range [][]string{{"migrate"}, {"migrate", "info"}, {"migrate", "validate"}} {
		e := newEnv(t)
		app := e.app(nil, tegeltest.WithCoreOptions(core.WithArgs(args)))
		d := sqlite.New(app)
		migrate.New(app, d, base(), migrate.WithOnStart(false))
		app.Hook(core.Hook{Name: "needs todo", Start: func(ctx context.Context) error {
			return d.CheckTables(ctx, "todo", map[string][]string{"todo": {"id"}})
		}})
		if err := app.RunContext(context.Background()); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
}

// Module tables come from migrations, so other commands that start hooks
// (`users create` on a fresh database) find them applied.
func TestOtherCommandsApplyOnStart(t *testing.T) {
	e := newEnv(t)
	app := e.app(nil, tegeltest.WithCoreOptions(core.WithArgs([]string{"hello"})))
	d := sqlite.New(app)
	migrate.New(app, d, base())
	app.Command(core.Command{Name: "hello", WithHooks: true, Run: func(ctx context.Context, _ []string) error {
		_, err := d.ExecContext(ctx, "INSERT INTO todo (title, done) VALUES ('x', 0)")
		return err
	}})
	if err := app.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestMergeRenumbersInOrder(t *testing.T) {
	users := fstest.MapFS{
		"V1__users_init.sql": file("CREATE TABLE users (id TEXT PRIMARY KEY);"),
		"V2__users_name.sql": file("ALTER TABLE users ADD COLUMN name TEXT;"),
		"embed.go":           file("package x"),
	}
	audit := fstest.MapFS{"V1__audit_init.sql": file("CREATE TABLE audit (id TEXT PRIMARY KEY);")}
	merged, err := migrate.Merge(users, audit, base())
	if err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(merged, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	eq(t, names, "R__open_todos.sql", "V1__users_init.sql", "V2__users_name.sql", "V3__audit_init.sql", "V4__create_todo.sql", "V5__add_done.sql")
	d := newEnv(t).mustDeploy(merged)
	if len(history(t, d)) != 6 {
		t.Fatalf("history %v", history(t, d))
	}
	if _, err := migrate.Merge(fstest.MapFS{"R__v.sql": file("x")}, fstest.MapFS{"R__v.sql": file("y")}); err == nil {
		t.Fatal("two repeatables with one name must fail")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("MustMerge must panic on an error")
		}
	}()
	migrate.MustMerge(fstest.MapFS{"v1.sql": file("x")})
}

// Two processes migrating one SQLite file at once, e.g. `app migrate`
// during a deploy next to a starting server: each migration runs once.
func TestConcurrentSQLiteMigratorsApplyEachMigrationOnce(t *testing.T) {
	e := newEnv(t)
	first := fstest.MapFS{"V0__init.sql": file("CREATE TABLE other (id INTEGER);")}
	e.mustDeploy(first) // the history table exists, as on any redeploy
	fsys := fstest.MapFS{
		"V0__init.sql": first["V0__init.sql"],
		"V1__seed.sql": file(`CREATE TABLE IF NOT EXISTS seed (n INTEGER);
INSERT INTO seed WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 100000) SELECT x FROM c;`),
	}
	var wg sync.WaitGroup
	dbs := make([]*db.DB, 2)
	errs := make([]error, 2)
	for i := range dbs {
		wg.Go(func() { dbs[i], errs[i] = e.deploy(fsys, "TEGEL_DB_BUSY_TIMEOUT=60s") })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("start: %v", err)
		}
	}
	var history, seeds int
	if err := dbs[0].QueryRowContext(context.Background(), `SELECT COUNT(*) FROM schema_history WHERE version = '1'`).Scan(&history); err != nil {
		t.Fatal(err)
	}
	if err := dbs[0].QueryRowContext(context.Background(), `SELECT COUNT(*) FROM seed`).Scan(&seeds); err != nil {
		t.Fatal(err)
	}
	if history != 1 || seeds != 100000 {
		t.Fatalf("V1 recorded %d times, %d seed rows", history, seeds)
	}
}
