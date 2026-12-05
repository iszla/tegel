package session

import (
	"context"
	"sync"
	"time"
)

// Record is a stored session. Data is the JSON-encoded session values.
type Record struct {
	Data    []byte
	Created time.Time
	Expires time.Time
	// Owner identifies who the session belongs to (auth sets the user's
	// subject at login), for "log out everywhere". Empty when anonymous.
	Owner string
}

// Store persists sessions. Keys are SHA-256 hashes of the cookie token, so a
// leaked store can't be used to hijack sessions. Load may return expired
// records; the manager checks Expires.
type Store interface {
	Load(ctx context.Context, key string) (Record, bool, error)
	Save(ctx context.Context, key string, r Record) error
	// Update replaces an existing record and reports whether there was
	// one; it never creates a record. Saves of a loaded session use it, so
	// a request that started before a logout can't bring the session back.
	Update(ctx context.Context, key string, r Record) (bool, error)
	Delete(ctx context.Context, key string) error
	DeleteExpired(ctx context.Context, now time.Time) (int, error)
}

// OwnerStore is a Store that can delete all sessions of an owner. The
// memory, SQL and Redis stores implement it.
type OwnerStore interface {
	Store
	// DeleteOwner deletes owner's sessions except the one stored under
	// except (may be empty) and returns how many it deleted.
	DeleteOwner(ctx context.Context, owner, except string) (int, error)
}

// MemoryStore keeps sessions in process memory. Sessions are lost on
// restart and aren't shared between replicas.
type MemoryStore struct {
	mu sync.Mutex
	m  map[string]Record
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore { return &MemoryStore{m: map[string]Record{}} }

// Load implements Store.
func (s *MemoryStore) Load(_ context.Context, key string) (Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.m[key]
	return r, ok, nil
}

// Save implements Store.
func (s *MemoryStore) Save(_ context.Context, key string, r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.Data = append([]byte(nil), r.Data...)
	s.m[key] = r
	return nil
}

// Update implements Store.
func (s *MemoryStore) Update(_ context.Context, key string, r Record) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[key]; !ok {
		return false, nil
	}
	r.Data = append([]byte(nil), r.Data...)
	s.m[key] = r
	return true, nil
}

// Delete implements Store.
func (s *MemoryStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, key)
	return nil
}

// DeleteOwner implements OwnerStore.
func (s *MemoryStore) DeleteOwner(_ context.Context, owner, except string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for k, r := range s.m {
		if owner != "" && r.Owner == owner && k != except {
			delete(s.m, k)
			n++
		}
	}
	return n, nil
}

// DeleteExpired implements Store.
func (s *MemoryStore) DeleteExpired(_ context.Context, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for k, r := range s.m {
		if !r.Expires.After(now) {
			delete(s.m, k)
			n++
		}
	}
	return n, nil
}
