// Package sqlite provides a SQLite database (pure Go, modernc.org/sqlite,
// no CGO) tuned for web services: WAL, busy timeout, foreign keys and
// immediate write transactions so concurrent writers wait instead of
// failing with SQLITE_BUSY.
//
//	store := sqlite.New(app)          // section "db", file data/app.db
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	msqlite "modernc.org/sqlite" // also registers the "sqlite" database/sql driver

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
)

// Memory is the path of a private in-memory database (one connection).
const Memory = ":memory:"

// Config is the database config section (default "db").
type Config struct {
	// Path is the database file; parent directories are created. ":memory:"
	// gives an in-memory database on a single connection.
	Path string `config:"path"`
	// JournalMode is WAL (recommended), DELETE, TRUNCATE, PERSIST, MEMORY or OFF.
	JournalMode string `config:"journal_mode"`
	// Synchronous is OFF, NORMAL (recommended with WAL), FULL or EXTRA.
	Synchronous string        `config:"synchronous"`
	BusyTimeout time.Duration `config:"busy_timeout"`
	ForeignKeys bool          `config:"foreign_keys"`
	// TimeFormat is how time.Time parameters are stored as text: "" (the
	// driver's default, time.Time.String), "sqlite" (2006-01-02
	// 15:04:05.999999999-07:00), "datetime" (2006-01-02 15:04:05) or
	// "rfc3339" (time.RFC3339Nano, as the ncruces driver writes it).
	TimeFormat string `config:"time_format"`
	db.Config
}

// Validate checks the pragmas.
func (c Config) Validate() error {
	var errs []error
	if c.Path == "" {
		errs = append(errs, errors.New("path must not be empty"))
	}
	switch strings.ToUpper(c.JournalMode) {
	case "WAL", "DELETE", "TRUNCATE", "PERSIST", "MEMORY", "OFF":
	default:
		errs = append(errs, fmt.Errorf("journal_mode %q is invalid", c.JournalMode))
	}
	switch strings.ToUpper(c.Synchronous) {
	case "OFF", "NORMAL", "FULL", "EXTRA":
	default:
		errs = append(errs, fmt.Errorf("synchronous %q is invalid", c.Synchronous))
	}
	switch c.TimeFormat {
	case "", "sqlite", "datetime", "rfc3339":
	default:
		errs = append(errs, fmt.Errorf("time_format %q: use sqlite, datetime or rfc3339", c.TimeFormat))
	}
	errs = append(errs, c.Config.Validate())
	return errors.Join(errs...)
}

type options struct {
	section string
	cfg     Config
}

// Option sets a code default; config still overrides it.
type Option func(*options)

// WithSection binds a different config section, for a second database.
func WithSection(name string) Option { return func(o *options) { o.section = name } }

// WithPath sets the default database file.
func WithPath(path string) Option { return func(o *options) { o.cfg.Path = path } }

// New registers a SQLite database. It connects when the app starts.
func New(app *core.App, opts ...Option) *db.DB {
	o := options{section: "db", cfg: Config{
		Path:        "data/app.db",
		JournalMode: "WAL",
		Synchronous: "NORMAL",
		BusyTimeout: 5 * time.Second,
		ForeignKeys: true,
		Config:      db.DefaultConfig(),
	}}
	for _, opt := range opts {
		opt(&o)
	}
	cfg := o.cfg
	_ = app.Bind(o.section, &cfg) // errors are reported by app.Start
	if cfg.Path == Memory {
		// Every connection to ":memory:" is a separate database.
		cfg.Pool = db.PoolConfig{MaxOpenConns: 1, MaxIdleConns: 1}
	}
	return db.Register(app, o.section, db.SQLite, cfg.Config, func(context.Context) (*sql.DB, error) {
		if cfg.Path != Memory {
			if err := os.MkdirAll(filepath.Dir(cfg.Path), 0o750); err != nil {
				return nil, err
			}
		}
		if cfg.TimeFormat == "rfc3339" {
			return sql.OpenDB(rfc3339Connector{dsn: dsn(cfg), drv: &msqlite.Driver{}}), nil
		}
		return sql.Open("sqlite", dsn(cfg))
	})
}

func dsn(c Config) string {
	q := url.Values{}
	q.Add("_pragma", "journal_mode("+c.JournalMode+")")
	q.Add("_pragma", "synchronous("+c.Synchronous+")")
	q.Add("_pragma", "busy_timeout("+strconv.FormatInt(c.BusyTimeout.Milliseconds(), 10)+")")
	fk := "0"
	if c.ForeignKeys {
		fk = "1"
	}
	q.Add("_pragma", "foreign_keys("+fk+")")
	q.Set("_txlock", "immediate")
	if c.TimeFormat == "sqlite" || c.TimeFormat == "datetime" {
		q.Set("_time_format", c.TimeFormat)
	}
	return "file:" + c.Path + "?" + q.Encode()
}
