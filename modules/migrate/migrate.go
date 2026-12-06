// Package migrate applies Flyway-style SQL migrations from an fs.FS:
//
//	V1__create_todo.sql      versioned: applied once, in version order
//	V1_1__add_index.sql      (V1.1 works too; versions compare numerically)
//	R__open_todos_view.sql   repeatable: re-applied whenever it changes
//
// Applied migrations are recorded with checksums in schema_history and
// validated on every run: editing an applied migration fails startup.
// Migrations are forward-only and each runs in its own transaction.
// Concurrent migrators apply each one once: on PostgreSQL an advisory lock
// serializes them; on SQLite the transaction that applies a migration also
// re-reads the history under its write lock.
package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"regexp"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
)

// Config is the "migrate" config section.
type Config struct {
	// OnStart applies pending migrations when the app starts serving.
	OnStart bool `config:"on_start"`
	// Table is the history table.
	Table string `config:"table"`
	// OutOfOrder allows applying versions older than the latest applied one.
	OutOfOrder bool `config:"out_of_order"`
	// BaselineVersion, when set and the history is empty, records a baseline
	// at this version first: older migrations are skipped (for adopting an
	// existing database).
	BaselineVersion string `config:"baseline_version"`
}

var identRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Validate checks the table name and baseline version.
func (c Config) Validate() error {
	var errs []error
	if !identRE.MatchString(c.Table) {
		errs = append(errs, fmt.Errorf("table %q must be a plain SQL identifier", c.Table))
	}
	if c.BaselineVersion != "" {
		if _, err := parseVersion(c.BaselineVersion); err != nil {
			errs = append(errs, fmt.Errorf("baseline_version: %w", err))
		}
	}
	return errors.Join(errs...)
}

// Option sets a code default; config still overrides it.
type Option func(*Config)

// WithOnStart sets whether migrations run when the app starts serving.
func WithOnStart(on bool) Option { return func(c *Config) { c.OnStart = on } }

// WithTable sets the history table name.
func WithTable(name string) Option { return func(c *Config) { c.Table = name } }

// Migrator applies migrations to one database.
type Migrator struct {
	cfg  Config
	db   *db.DB
	fsys fs.FS
	app  *core.App
}

// New registers migrations for database. They are applied on start
// (after the database connects) and via the `migrate` command.
func New(app *core.App, database *db.DB, fsys fs.FS, opts ...Option) *Migrator {
	cfg := Config{OnStart: true, Table: "schema_history"}
	for _, o := range opts {
		o(&cfg)
	}
	m := &Migrator{db: database, fsys: fsys, app: app}
	if app.Bind("migrate", &cfg) != nil {
		return m // errors are reported by app.Start
	}
	m.cfg = cfg
	app.Hook(core.Hook{Name: "migrate", Start: func(ctx context.Context) error {
		// Every command that starts hooks gets the schema (module tables
		// come from migrations), except migrate's own, which decide.
		if !cfg.OnStart || app.CommandName() == "migrate" {
			return nil
		}
		_, err := m.Migrate(ctx)
		return err
	}})
	app.Command(core.Command{
		Name:      "migrate",
		Usage:     "apply migrations; or: migrate info | validate | baseline [version]",
		WithHooks: true,
		// Modules constructed after migrate check for the tables it creates.
		HooksUntil: "migrate",
		Run:        m.command,
	})
	return m
}

func (m *Migrator) command(ctx context.Context, args []string) error {
	out := m.app.Stdout()
	switch {
	case len(args) == 0:
		n, err := m.Migrate(ctx)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "applied %d migration(s)\n", n)
		return err
	case args[0] == "info" && len(args) == 1:
		infos, err := m.Info(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "VERSION\tDESCRIPTION\tTYPE\tSTATE\tINSTALLED ON\tSCRIPT")
		for _, s := range infos {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", s.Version, s.Description, s.Type, s.State, s.InstalledOn, s.Script)
		}
		return tw.Flush()
	case args[0] == "validate" && len(args) == 1:
		return m.Validate(ctx)
	case args[0] == "baseline" && len(args) <= 2:
		v := m.cfg.BaselineVersion
		if len(args) == 2 {
			v = args[1]
		}
		if v == "" {
			v = "1"
		}
		return m.Baseline(ctx, v)
	default:
		return errors.New("usage: migrate [info | validate | baseline [version]]")
	}
}

// Migrate validates the history and applies pending migrations. It returns
// how many were applied.
func (m *Migrator) Migrate(ctx context.Context) (int, error) {
	scripts, err := loadScripts(m.fsys)
	if err != nil {
		return 0, err
	}
	applied := 0
	log := m.app.Logger("migrate")
	err = m.locked(ctx, func(conn *sql.Conn) error {
		for {
			start := time.Now()
			s, ok, err := m.applyNext(ctx, conn, scripts, start)
			if err != nil || !ok {
				return err
			}
			log.InfoContext(ctx, "applied migration", "script", s.name, "duration", time.Since(start))
			applied++
		}
	})
	return applied, err
}

// applyNext applies the first pending migration, if any, in one
// transaction that also reads the history and plans. Postgres holds the
// advisory lock already; on SQLite the transaction is IMMEDIATE, so its
// write lock keeps another process from applying the same migration.
func (m *Migrator) applyNext(ctx context.Context, conn *sql.Conn, scripts []script, start time.Time) (script, bool, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return script{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := m.history(ctx, tx)
	if err != nil {
		return script{}, false, err
	}
	if len(rows) == 0 && m.cfg.BaselineVersion != "" {
		empty, err := m.emptySchema(ctx, tx)
		if err != nil {
			return script{}, false, err
		}
		if !empty {
			if err := m.insertBaseline(ctx, tx, m.cfg.BaselineVersion); err != nil {
				return script{}, false, err
			}
			if rows, err = m.history(ctx, tx); err != nil {
				return script{}, false, err
			}
		}
	}
	p := makePlan(scripts, rows, m.cfg.OutOfOrder)
	if err := p.err(); err != nil {
		return script{}, false, err
	}
	if len(p.pending) == 0 {
		return script{}, false, tx.Commit() // keeps a baseline just recorded
	}
	s := p.pending[0]
	if _, err := tx.ExecContext(ctx, s.sql); err != nil {
		return script{}, false, fmt.Errorf("migration %s failed: %w", s.name, err)
	}
	var version any
	if !s.repeatable() {
		version = s.version.String()
	}
	if err := m.insert(ctx, tx, version, s.description, typeSQL, s.name, s.checksum, time.Since(start)); err != nil {
		return script{}, false, fmt.Errorf("migration %s failed: record in %s: %w", s.name, m.cfg.Table, err)
	}
	if err := tx.Commit(); err != nil {
		return script{}, false, fmt.Errorf("migration %s failed: %w", s.name, err)
	}
	return s, true, nil
}

// Validate reports edited, missing or out-of-order migrations without
// applying anything.
func (m *Migrator) Validate(ctx context.Context) error {
	scripts, err := loadScripts(m.fsys)
	if err != nil {
		return err
	}
	return m.locked(ctx, func(conn *sql.Conn) error {
		rows, err := m.history(ctx, conn)
		if err != nil {
			return err
		}
		return makePlan(scripts, rows, m.cfg.OutOfOrder).err()
	})
}

// Info lists every migration with its state.
func (m *Migrator) Info(ctx context.Context) ([]Status, error) {
	scripts, err := loadScripts(m.fsys)
	if err != nil {
		return nil, err
	}
	var infos []Status
	err = m.locked(ctx, func(conn *sql.Conn) error {
		rows, err := m.history(ctx, conn)
		if err != nil {
			return err
		}
		infos = makePlan(scripts, rows, m.cfg.OutOfOrder).info
		return nil
	})
	return infos, err
}

// Baseline records version as the starting point of an empty history, so
// older migrations are never applied (for adopting an existing database).
func (m *Migrator) Baseline(ctx context.Context, v string) error {
	if _, err := parseVersion(v); err != nil {
		return err
	}
	return m.locked(ctx, func(conn *sql.Conn) error {
		tx, err := conn.BeginTx(ctx, nil) // IMMEDIATE on SQLite: the check and the insert are atomic
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		rows, err := m.history(ctx, tx)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			return fmt.Errorf("cannot baseline: %s already has %d entries", m.cfg.Table, len(rows))
		}
		if err := m.insertBaseline(ctx, tx, v); err != nil {
			return err
		}
		return tx.Commit()
	})
}

// locked runs fn on a dedicated connection holding the migration lock,
// after making sure the history table exists.
func (m *Migrator) locked(ctx context.Context, fn func(*sql.Conn) error) error {
	conn, err := m.db.SQL().Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if m.db.Dialect() == db.Postgres {
		key := int64(crc32.ChecksumIEEE([]byte("tegel-migrate:" + m.cfg.Table)))
		if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", key); err != nil {
			return fmt.Errorf("acquire migration lock: %w", err)
		}
		defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", key) }()
	}
	if err := m.ensureTable(ctx, conn); err != nil {
		return err
	}
	return fn(conn)
}

// emptySchema reports whether the database has no tables besides the
// history table: a new install, which gets every migration even with
// baseline_version set.
func (m *Migrator) emptySchema(ctx context.Context, conn querier) (bool, error) {
	q := `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> ?`
	if m.db.Dialect() == db.Postgres {
		q = `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name <> $1`
	}
	var n int
	if err := conn.QueryRowContext(ctx, q, strings.ToLower(m.cfg.Table)).Scan(&n); err != nil {
		return false, fmt.Errorf("inspect schema: %w", err)
	}
	return n == 0, nil
}

func (m *Migrator) ensureTable(ctx context.Context, conn *sql.Conn) error {
	ts, now := "TIMESTAMP", "CURRENT_TIMESTAMP"
	if m.db.Dialect() == db.Postgres {
		ts, now = "TIMESTAMPTZ", "now()"
	}
	//nolint:gosec // table is validated as a plain identifier in Config.Validate
	stmt := `CREATE TABLE IF NOT EXISTS ` + m.cfg.Table + ` (
		installed_rank    INTEGER PRIMARY KEY,
		version           TEXT,
		description       TEXT NOT NULL,
		type              TEXT NOT NULL,
		script            TEXT NOT NULL,
		checksum          BIGINT,
		installed_on      ` + ts + ` NOT NULL DEFAULT ` + now + `,
		execution_time_ms INTEGER NOT NULL,
		success           BOOLEAN NOT NULL
	)`
	if _, err := conn.ExecContext(ctx, stmt); err != nil {
		return fmt.Errorf("create %s: %w", m.cfg.Table, err)
	}
	return nil
}

// querier is a connection or a transaction.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (m *Migrator) history(ctx context.Context, conn querier) ([]row, error) {
	//nolint:gosec // table is validated as a plain identifier in Config.Validate
	rs, err := conn.QueryContext(ctx, `SELECT installed_rank, COALESCE(version, ''), description, type, script,
		COALESCE(checksum, 0), installed_on, success FROM `+m.cfg.Table+` ORDER BY installed_rank`)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", m.cfg.Table, err)
	}
	defer rs.Close()
	var out []row
	for rs.Next() {
		var r row
		var installed any
		if err := rs.Scan(&r.rank, &r.version, &r.description, &r.typ, &r.script, &r.checksum, &installed, &r.success); err != nil {
			return nil, err
		}
		switch t := installed.(type) {
		case time.Time:
			r.installedOn = t.UTC().Format(time.DateTime)
		default:
			r.installedOn = fmt.Sprint(t)
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

func (m *Migrator) insert(ctx context.Context, tx *sql.Tx, version any, description, typ, scriptName string, checksum any, took time.Duration) error {
	ph := m.db.Dialect().Placeholder
	//nolint:gosec // table is validated as a plain identifier in Config.Validate
	stmt := `INSERT INTO ` + m.cfg.Table + ` (installed_rank, version, description, type, script, checksum, execution_time_ms, success)
		SELECT COALESCE(MAX(installed_rank), 0) + 1, ` + ph(1) + `, ` + ph(2) + `, ` + ph(3) + `, ` + ph(4) + `, ` + ph(5) + `, ` + ph(6) + `, TRUE FROM ` + m.cfg.Table
	_, err := tx.ExecContext(ctx, stmt, version, description, typ, scriptName, checksum, took.Milliseconds())
	return err
}

func (m *Migrator) insertBaseline(ctx context.Context, tx *sql.Tx, v string) error {
	parsed, err := parseVersion(v)
	if err != nil {
		return err
	}
	if err := m.insert(ctx, tx, parsed.String(), "<< Baseline >>", typeBaseline, "<< Baseline >>", nil, 0); err != nil {
		return fmt.Errorf("baseline: %w", err)
	}
	return nil
}
