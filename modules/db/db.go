// Package db holds what every SQL database module shares: a *DB usable as
// sqlc's DBTX from construction time (connected when the app starts),
// transactions, pool settings, connect-with-retry and a readiness check.
// Driver modules (db/postgres, db/sqlite) build on Register.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/health"
)

// Dialect identifies the SQL flavor.
type Dialect string

// Supported dialects.
const (
	Postgres Dialect = "postgres"
	SQLite   Dialect = "sqlite"
)

// Placeholder returns the bind parameter for position n (1-based).
func (d Dialect) Placeholder(n int) string {
	if d == Postgres {
		return "$" + strconv.Itoa(n)
	}
	return "?"
}

// Config is shared by driver modules; they embed it in their own section.
type Config struct {
	// ConnectTimeout bounds connecting at startup, retrying while the
	// database comes up (e.g. a compose service starting in parallel).
	ConnectTimeout time.Duration `config:"connect_timeout"`
	Pool           PoolConfig    `config:"pool"`
}

// PoolConfig tunes database/sql's connection pool.
type PoolConfig struct {
	MaxOpenConns    int           `config:"max_open_conns"`
	MaxIdleConns    int           `config:"max_idle_conns"`
	ConnMaxLifetime time.Duration `config:"conn_max_lifetime"`
	ConnMaxIdleTime time.Duration `config:"conn_max_idle_time"`
}

// DefaultConfig: 30s connect timeout, 10 open / 5 idle connections.
func DefaultConfig() Config {
	return Config{
		ConnectTimeout: 30 * time.Second,
		Pool: PoolConfig{
			MaxOpenConns:    10,
			MaxIdleConns:    5,
			ConnMaxLifetime: 30 * time.Minute,
			ConnMaxIdleTime: 5 * time.Minute,
		},
	}
}

// Validate rejects negative pool sizes and timeouts.
func (c Config) Validate() error {
	if c.ConnectTimeout <= 0 {
		return errors.New("connect_timeout must be positive")
	}
	if c.Pool.MaxOpenConns < 0 || c.Pool.MaxIdleConns < 0 {
		return errors.New("pool sizes must not be negative")
	}
	return nil
}

// DB is a database handle that becomes usable when the app starts. It
// implements sqlc's DBTX, so generated queries can be built in constructors:
//
//	queries := store.New(pg.DB())
type DB struct {
	name    string
	dialect Dialect
	sql     atomic.Pointer[sql.DB]
}

// Register creates the DB for a driver module: open runs on start (no I/O
// in constructors), the pool is configured, connectivity is retried until
// cfg.ConnectTimeout, a readiness check named name is added and the pool is
// closed on stop.
func Register(app *core.App, name string, dialect Dialect, cfg Config, open func(ctx context.Context) (*sql.DB, error)) *DB {
	d := &DB{name: name, dialect: dialect}
	log := app.Logger(name)
	app.Hook(core.Hook{
		Name: name,
		Start: func(ctx context.Context) error {
			sqlDB, err := open(ctx)
			if err != nil {
				return err
			}
			p := cfg.Pool
			sqlDB.SetMaxOpenConns(p.MaxOpenConns)
			sqlDB.SetMaxIdleConns(p.MaxIdleConns)
			sqlDB.SetConnMaxLifetime(p.ConnMaxLifetime)
			sqlDB.SetConnMaxIdleTime(p.ConnMaxIdleTime)
			if err := connect(ctx, sqlDB, cfg.ConnectTimeout, func(attempt int, err error) {
				log.WarnContext(ctx, "database not reachable yet, retrying", "attempt", attempt, "error", err)
			}); err != nil {
				_ = sqlDB.Close()
				return err
			}
			d.sql.Store(sqlDB)
			log.InfoContext(ctx, "connected", "dialect", string(dialect))
			return nil
		},
		Stop: func(context.Context) error {
			if sqlDB := d.sql.Load(); sqlDB != nil {
				return sqlDB.Close()
			}
			return nil
		},
	})
	app.Health().Add(health.Check{Name: name, Kind: health.Readiness, Func: d.Ping})
	return d
}

func connect(ctx context.Context, sqlDB *sql.DB, timeout time.Duration, onRetry func(int, error)) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	backoff := 100 * time.Millisecond
	for attempt := 1; ; attempt++ {
		err := sqlDB.PingContext(ctx)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return fmt.Errorf("connect within %s: %w", timeout, err)
		}
		onRetry(attempt, err)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return fmt.Errorf("connect within %s: %w", timeout, err)
		}
		backoff = min(backoff*2, 2*time.Second)
	}
}

// Name is the module/section name, e.g. "db".
func (d *DB) Name() string { return d.name }

// Dialect is the SQL flavor.
func (d *DB) Dialect() Dialect { return d.dialect }

// SQL returns the underlying pool. It panics before the app has started.
func (d *DB) SQL() *sql.DB {
	sqlDB := d.sql.Load()
	if sqlDB == nil {
		panic(fmt.Sprintf("db %q used before the app started", d.name))
	}
	return sqlDB
}

// Ping checks connectivity.
func (d *DB) Ping(ctx context.Context) error { return d.SQL().PingContext(ctx) }

// ExecContext implements sqlc's DBTX.
func (d *DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return d.SQL().ExecContext(ctx, query, args...)
}

// PrepareContext implements sqlc's DBTX.
func (d *DB) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return d.SQL().PrepareContext(ctx, query)
}

// QueryContext implements sqlc's DBTX.
func (d *DB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return d.SQL().QueryContext(ctx, query, args...)
}

// QueryRowContext implements sqlc's DBTX.
func (d *DB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return d.SQL().QueryRowContext(ctx, query, args...)
}

// Tx runs fn in a transaction: committed if fn returns nil, rolled back if
// it returns an error or panics (the panic is re-raised).
//
//	err := pg.DB().Tx(ctx, func(tx *sql.Tx) error {
//	    q := queries.WithTx(tx)
//	    ...
//	})
func (d *DB) Tx(ctx context.Context, fn func(tx *sql.Tx) error) (err error) {
	tx, err := d.SQL().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) && err != nil {
				err = errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
			}
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	committed = true
	return nil
}

// Querier is what code reads through that works in a transaction (*sql.Tx)
// as well as on the pool (*DB, *sql.DB) or sqlc's DBTX.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// CheckTables makes sure the tables a module needs exist with the given
// columns. Modules call it at start instead of creating tables: their SQL
// is in the service's migrations. The error names what is missing and
// how to get it, prefixed with module: its path in tegel's modules/, such
// as auth/oidc, which `tegel migrations` takes.
func (d *DB) CheckTables(ctx context.Context, module string, tables map[string][]string) error {
	var problems []string
	for _, table := range slices.Sorted(maps.Keys(tables)) {
		cols := tables[table]
		if _, err := d.ExecContext(ctx, "SELECT "+strings.Join(cols, ", ")+" FROM "+table+" WHERE 1 = 0"); err == nil {
			continue
		}
		if _, err := d.ExecContext(ctx, "SELECT 1 FROM "+table+" WHERE 1 = 0"); err != nil {
			problems = append(problems, "table "+table+" is missing")
			continue
		}
		var missing []string
		for _, c := range cols {
			if _, err := d.ExecContext(ctx, "SELECT "+c+" FROM "+table+" WHERE 1 = 0"); err != nil {
				missing = append(missing, c)
			}
		}
		slices.Sort(missing)
		problems = append(problems, table+" lacks columns "+strings.Join(missing, ", "))
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("%s: %s; add the module's migrations to the service's migrations/ (`tegel migrations %s`) and let migrate apply them", module, strings.Join(problems, "; "), module)
}
