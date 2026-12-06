// Package postgres provides a PostgreSQL database through pgx's
// database/sql driver, so the same *db.DB, sqlc code and migrations work
// as with SQLite.
//
//	pg := postgres.New(app)      // TEGEL_DB_URL=postgres://user:pass@host:5432/app
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"net/url"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
)

// Config is the database config section (default "db").
type Config struct {
	// URL is a postgres:// connection URL. Its password is redacted in
	// `config print`; prefer TEGEL_DB_URL_FILE for secrets.
	URL string `config:"url"`
	db.Config
}

// Validate requires a postgres URL.
func (c Config) Validate() error {
	if c.URL == "" {
		return errors.Join(errors.New("url is required (e.g. TEGEL_DB_URL=postgres://user:pass@host:5432/app)"), c.Config.Validate())
	}
	u, err := url.Parse(c.URL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return errors.Join(errors.New("url must be a postgres:// URL"), c.Config.Validate())
	}
	return c.Config.Validate()
}

type options struct {
	section string
	cfg     Config
}

// Option sets a code default; config still overrides it.
type Option func(*options)

// WithSection binds a different config section, for a second database.
func WithSection(name string) Option { return func(o *options) { o.section = name } }

// WithURL sets a default URL (handy for local development).
func WithURL(u string) Option { return func(o *options) { o.cfg.URL = u } }

// New registers a PostgreSQL database. It connects when the app starts,
// retrying until connect_timeout.
func New(app *core.App, opts ...Option) *db.DB {
	o := options{section: "db", cfg: Config{Config: db.DefaultConfig()}}
	for _, opt := range opts {
		opt(&o)
	}
	cfg := o.cfg
	_ = app.Bind(o.section, &cfg) // errors are reported by app.Start
	return db.Register(app, o.section, db.Postgres, cfg.Config, func(context.Context) (*sql.DB, error) {
		return sql.Open("pgx", cfg.URL)
	})
}
