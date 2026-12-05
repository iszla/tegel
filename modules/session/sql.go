package session

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/db"
)

// SQLStore keeps sessions in a table of a tegel database (SQLite or
// Postgres). The table is created when the app starts, if it doesn't exist.
type SQLStore struct {
	db    *db.DB
	table string
	err   error
}

// SQLOption configures a SQLStore.
type SQLOption func(*SQLStore)

// WithTable sets the table name (default tegel_sessions).
func WithTable(name string) SQLOption { return func(s *SQLStore) { s.table = name } }

var (
	identifier  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	placeholder = regexp.MustCompile(`\$\d+`)
)

// NewSQLStore returns a store on database. Pass it to New with WithStore.
func NewSQLStore(database *db.DB, opts ...SQLOption) *SQLStore {
	s := &SQLStore{db: database, table: "tegel_sessions"}
	for _, o := range opts {
		o(s)
	}
	if !identifier.MatchString(s.table) {
		s.err = fmt.Errorf("session table %q is not a valid identifier", s.table)
	}
	return s
}

// q rewrites $n placeholders for the database's dialect.
func (s *SQLStore) q(query string) string {
	query = strings.ReplaceAll(query, "{table}", s.table)
	if s.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (s *SQLStore) init(ctx context.Context) error {
	if s.err != nil {
		return s.err
	}
	blob := "BLOB"
	if s.db.Dialect() == db.Postgres {
		blob = "BYTEA"
	}
	_, err := s.db.ExecContext(ctx, s.q(`CREATE TABLE IF NOT EXISTS {table} (
	key        TEXT PRIMARY KEY,
	data       `+blob+` NOT NULL,
	created_ms BIGINT NOT NULL,
	expires_ms BIGINT NOT NULL,
	owner      TEXT NOT NULL DEFAULT ''
)`))
	if err != nil {
		return err
	}
	for _, stmt := range []string{
		`CREATE INDEX IF NOT EXISTS {table}_expires ON {table} (expires_ms)`,
		`CREATE INDEX IF NOT EXISTS {table}_owner ON {table} (owner)`,
	} {
		if _, err := s.db.ExecContext(ctx, s.q(stmt)); err != nil {
			return err
		}
	}
	return nil
}

// Load implements Store.
func (s *SQLStore) Load(ctx context.Context, key string) (Record, bool, error) {
	var r Record
	var created, expires int64
	err := s.db.QueryRowContext(ctx, s.q(`SELECT data, created_ms, expires_ms, owner FROM {table} WHERE key = $1`), key).Scan(&r.Data, &created, &expires, &r.Owner)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	r.Created, r.Expires = time.UnixMilli(created), time.UnixMilli(expires)
	return r, true, nil
}

// Save implements Store.
func (s *SQLStore) Save(ctx context.Context, key string, r Record) error {
	_, err := s.db.ExecContext(ctx, s.q(`INSERT INTO {table} (key, data, created_ms, expires_ms, owner) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (key) DO UPDATE SET data = excluded.data, created_ms = excluded.created_ms, expires_ms = excluded.expires_ms, owner = excluded.owner`),
		key, r.Data, r.Created.UnixMilli(), r.Expires.UnixMilli(), r.Owner)
	return err
}

// Update implements Store.
func (s *SQLStore) Update(ctx context.Context, key string, r Record) (bool, error) {
	res, err := s.db.ExecContext(ctx, s.q(`UPDATE {table} SET data = $1, created_ms = $2, expires_ms = $3, owner = $4 WHERE key = $5`),
		r.Data, r.Created.UnixMilli(), r.Expires.UnixMilli(), r.Owner, key)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Delete implements Store.
func (s *SQLStore) Delete(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, s.q(`DELETE FROM {table} WHERE key = $1`), key)
	return err
}

// DeleteOwner implements OwnerStore.
func (s *SQLStore) DeleteOwner(ctx context.Context, owner, except string) (int, error) {
	if owner == "" {
		return 0, nil
	}
	res, err := s.db.ExecContext(ctx, s.q(`DELETE FROM {table} WHERE owner = $1 AND key <> $2`), owner, except)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// DeleteExpired implements Store.
func (s *SQLStore) DeleteExpired(ctx context.Context, now time.Time) (int, error) {
	res, err := s.db.ExecContext(ctx, s.q(`DELETE FROM {table} WHERE expires_ms <= $1`), now.UnixMilli())
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
