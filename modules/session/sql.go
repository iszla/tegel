package session

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"regexp"
	"time"

	"github.com/iszla/tegel/modules/db"
)

// Migrations are the SQL store's SQL (table tegel_sessions). The service
// applies them through its migrations/ folder; see modules/migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// SQLStore keeps sessions in table tegel_sessions of a tegel database
// (SQLite or Postgres), from Migrations; it is checked when the app starts.
type SQLStore struct {
	db *db.DB
}

var placeholder = regexp.MustCompile(`\$\d+`)

// NewSQLStore returns a store on database. Pass it to New with WithStore.
func NewSQLStore(database *db.DB) *SQLStore {
	return &SQLStore{db: database}
}

// q rewrites $n placeholders for the database's dialect.
func (s *SQLStore) q(query string) string {
	if s.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (s *SQLStore) init(ctx context.Context) error {
	return s.db.CheckTables(ctx, "session", map[string][]string{
		"tegel_sessions": {"key", "data", "created_ms", "expires_ms", "owner"},
	})
}

// Load implements Store.
func (s *SQLStore) Load(ctx context.Context, key string) (Record, bool, error) {
	var r Record
	var created, expires int64
	err := s.db.QueryRowContext(ctx, s.q(`SELECT data, created_ms, expires_ms, owner FROM tegel_sessions WHERE key = $1`), key).Scan(&r.Data, &created, &expires, &r.Owner)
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
	_, err := s.db.ExecContext(ctx, s.q(`INSERT INTO tegel_sessions (key, data, created_ms, expires_ms, owner) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (key) DO UPDATE SET data = excluded.data, created_ms = excluded.created_ms, expires_ms = excluded.expires_ms, owner = excluded.owner`),
		key, r.Data, r.Created.UnixMilli(), r.Expires.UnixMilli(), r.Owner)
	return err
}

// Update implements Store.
func (s *SQLStore) Update(ctx context.Context, key string, r Record) (bool, error) {
	res, err := s.db.ExecContext(ctx, s.q(`UPDATE tegel_sessions SET data = $1, created_ms = $2, expires_ms = $3, owner = $4 WHERE key = $5`),
		r.Data, r.Created.UnixMilli(), r.Expires.UnixMilli(), r.Owner, key)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Delete implements Store.
func (s *SQLStore) Delete(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, s.q(`DELETE FROM tegel_sessions WHERE key = $1`), key)
	return err
}

// DeleteOwner implements OwnerStore.
func (s *SQLStore) DeleteOwner(ctx context.Context, owner, except string) (int, error) {
	if owner == "" {
		return 0, nil
	}
	res, err := s.db.ExecContext(ctx, s.q(`DELETE FROM tegel_sessions WHERE owner = $1 AND key <> $2`), owner, except)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// DeleteExpired implements Store.
func (s *SQLStore) DeleteExpired(ctx context.Context, now time.Time) (int, error) {
	res, err := s.db.ExecContext(ctx, s.q(`DELETE FROM tegel_sessions WHERE expires_ms <= $1`), now.UnixMilli())
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}
