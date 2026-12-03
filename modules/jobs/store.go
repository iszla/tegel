package jobs

import (
	"context"
	"fmt"
	"regexp"
	"strings"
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

// SQLStore keeps leases in a table of a tegel database (SQLite or
// Postgres), shared by all replicas. The table is created at start.
type SQLStore struct {
	db    *db.DB
	table string
	err   error
}

var (
	identifier  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	placeholder = regexp.MustCompile(`\$\d+`)
)

// NewSQLStore returns a store on database, in table tegel_job_leases
// unless table is given.
func NewSQLStore(database *db.DB, table ...string) *SQLStore {
	s := &SQLStore{db: database, table: "tegel_job_leases"}
	if len(table) > 0 {
		s.table = table[0]
	}
	if !identifier.MatchString(s.table) {
		s.err = fmt.Errorf("jobs: lease table %q is not a valid identifier", s.table)
	}
	return s
}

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
	_, err := s.db.ExecContext(ctx, s.q(`CREATE TABLE IF NOT EXISTS {table} (
	key       TEXT PRIMARY KEY,
	holder    TEXT NOT NULL,
	until_ms  BIGINT NOT NULL
)`))
	return err
}

// Acquire implements Store.
func (s *SQLStore) Acquire(ctx context.Context, key, holder string, now, until time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, s.q(`INSERT INTO {table} (key, holder, until_ms) VALUES ($1, $2, $3)
ON CONFLICT (key) DO UPDATE SET holder = excluded.holder, until_ms = excluded.until_ms
WHERE {table}.until_ms <= $4 OR {table}.holder = excluded.holder`), key, holder, until.UnixMilli(), now.UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// Release implements Store.
func (s *SQLStore) Release(ctx context.Context, key, holder string) error {
	_, err := s.db.ExecContext(ctx, s.q(`DELETE FROM {table} WHERE key = $1 AND holder = $2`), key, holder)
	return err
}

// DeleteExpired implements Store.
func (s *SQLStore) DeleteExpired(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, s.q(`DELETE FROM {table} WHERE until_ms <= $1`), now.UnixMilli())
	return err
}
