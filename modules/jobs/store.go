package jobs

import (
	"context"
	"embed"
	"regexp"
	"sync"
	"time"

	"github.com/iszla/tegel/modules/db"
)

// Store holds leases: named locks with an owner and an expiry. Jobs uses
// them to claim schedule slots and to keep a job from running twice at
// once across replicas.
type Store interface {
	// Acquire takes key for holder until the given time. It succeeds if key
	// is free, expired at now, or already held by holder (which renews it).
	Acquire(ctx context.Context, key, holder string, now, until time.Time) (bool, error)
	// Release frees key if holder has it.
	Release(ctx context.Context, key, holder string) error
	// DeleteExpired removes leases that expired before now.
	DeleteExpired(ctx context.Context, now time.Time) error
}

type lease struct {
	holder string
	until  time.Time
}

// MemoryStore keeps leases in process memory: enough for a single
// instance.
type MemoryStore struct {
	mu sync.Mutex
	m  map[string]lease
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore { return &MemoryStore{m: map[string]lease{}} }

// Acquire implements Store.
func (s *MemoryStore) Acquire(_ context.Context, key, holder string, now, until time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.m[key]; ok && l.holder != holder && l.until.After(now) {
		return false, nil
	}
	s.m[key] = lease{holder: holder, until: until}
	return true, nil
}

// Release implements Store.
func (s *MemoryStore) Release(_ context.Context, key, holder string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m[key].holder == holder {
		delete(s.m, key)
	}
	return nil
}

// DeleteExpired implements Store.
func (s *MemoryStore) DeleteExpired(_ context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, l := range s.m {
		if !l.until.After(now) {
			delete(s.m, k)
		}
	}
	return nil
}

// Migrations are the module's SQL (tables tegel_job_leases and
// tegel_job_items). The service applies them through its migrations/
// folder; see modules/migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// SQLStore keeps leases in table tegel_job_leases of a tegel database
// (SQLite or Postgres), shared by all replicas. The table comes from
// Migrations and is checked at start.
type SQLStore struct {
	db *db.DB
}

var placeholder = regexp.MustCompile(`\$\d+`)

// NewSQLStore returns a store on database.
func NewSQLStore(database *db.DB) *SQLStore {
	return &SQLStore{db: database}
}

func (s *SQLStore) q(query string) string {
	if s.db.Dialect() == db.Postgres {
		return query
	}
	return placeholder.ReplaceAllString(query, "?")
}

func (s *SQLStore) init(ctx context.Context) error {
	return s.db.CheckTables(ctx, "jobs", map[string][]string{
		"tegel_job_leases": {"key", "holder", "until_ms"},
	})
}

// Acquire implements Store.
func (s *SQLStore) Acquire(ctx context.Context, key, holder string, now, until time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, s.q(`INSERT INTO tegel_job_leases (key, holder, until_ms) VALUES ($1, $2, $3)
ON CONFLICT (key) DO UPDATE SET holder = excluded.holder, until_ms = excluded.until_ms
WHERE tegel_job_leases.until_ms <= $4 OR tegel_job_leases.holder = excluded.holder`), key, holder, until.UnixMilli(), now.UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// Release implements Store.
func (s *SQLStore) Release(ctx context.Context, key, holder string) error {
	_, err := s.db.ExecContext(ctx, s.q(`DELETE FROM tegel_job_leases WHERE key = $1 AND holder = $2`), key, holder)
	return err
}

// DeleteExpired implements Store.
func (s *SQLStore) DeleteExpired(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, s.q(`DELETE FROM tegel_job_leases WHERE until_ms <= $1`), now.UnixMilli())
	return err
}
