// Package cache is an in-memory cache with TTL, LRU eviction and
// single-flight loading: concurrent misses for a key share one load.
package cache

import (
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"github.com/iszla/tegel/core"
)

// Config is the cache_<name> config section.
type Config struct {
	Enabled    bool          `config:"enabled"`
	TTL        time.Duration `config:"ttl"`
	MaxEntries int           `config:"max_entries"`
}

// Validate checks the config.
func (c Config) Validate() error {
	if c.TTL <= 0 || c.MaxEntries < 1 {
		return errors.New("ttl must be positive and max_entries at least 1")
	}
	return nil
}

// Option sets defaults.
type Option func(*options)

type options struct {
	cfg   Config
	now   func() time.Time
	store Store
}

// Store is a shared cache backend (e.g. redis.NewCacheStore). Values are
// JSON-encoded; keys are "<cache name>:<key>", with a string key as it is
// and any other key JSON-encoded.
type Store interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	// Clear deletes every key starting with prefix.
	Clear(ctx context.Context, prefix string) error
}

// WithStore keeps entries in a shared store instead of process memory, so
// replicas share them and they survive restarts. max_entries doesn't
// apply; the store's own eviction does.
func WithStore(s Store) Option { return func(o *options) { o.store = s } }

// TTL sets how long entries live (default 5m).
func TTL(d time.Duration) Option { return func(o *options) { o.cfg.TTL = d } }

// MaxEntries bounds the cache; the least recently used entry goes first
// (default 10000).
func MaxEntries(n int) Option { return func(o *options) { o.cfg.MaxEntries = n } }

// WithClock replaces time.Now (tests).
func WithClock(now func() time.Time) Option { return func(o *options) { o.now = now } }

// Stats counts cache activity since start.
type Stats struct {
	Hits, Misses, Evictions, Loads uint64
	Entries                        int
}

type entry[K comparable, V any] struct {
	key     K
	value   V
	expires time.Time
}

type call[V any] struct {
	done  chan struct{}
	value V
	err   error
	// stale is set (under mu) when Delete or Clear ran during the load:
	// the value was read before them, so it isn't cached.
	stale bool
}

// Cache maps K to V in memory, per replica.
type Cache[K comparable, V any] struct {
	cfg   Config
	now   func() time.Time
	name  string
	store Store
	log   *slog.Logger

	mu       sync.Mutex
	items    map[K]*list.Element
	lru      *list.List
	inflight map[K]*call[V]
	stats    Stats
}

var validName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// New creates a cache whose settings live in section cache_<name>.
func New[K comparable, V any](app *core.App, name string, opts ...Option) *Cache[K, V] {
	o := options{cfg: Config{Enabled: true, TTL: 5 * time.Minute, MaxEntries: 10_000}, now: time.Now}
	for _, opt := range opts {
		opt(&o)
	}
	c := &Cache[K, V]{cfg: o.cfg, now: o.now, name: name, store: o.store, log: app.Logger("cache").With("cache", name), items: map[K]*list.Element{}, lru: list.New(), inflight: map[K]*call[V]{}}
	if !validName.MatchString(name) {
		app.AddError(fmt.Errorf("cache: name %q must be lowercase letters, digits and _", name))
		return c
	}
	if err := app.Bind("cache_"+name, &c.cfg); err != nil {
		return c
	}
	if c.store != nil {
		return c
	}
	stop := make(chan struct{})
	app.Hook(core.Hook{
		Name: "cache_" + name,
		Start: func(context.Context) error {
			go c.janitor(stop)
			return nil
		},
		Stop: func(context.Context) error { close(stop); return nil },
	})
	return c
}

func (c *Cache[K, V]) janitor(stop <-chan struct{}) {
	t := time.NewTicker(max(c.cfg.TTL, time.Second))
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			c.removeExpired()
		}
	}
}

func (c *Cache[K, V]) removeExpired() {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	for e := c.lru.Back(); e != nil; {
		prev := e.Prev()
		if en := e.Value.(*entry[K, V]); !now.Before(en.expires) { //nolint:forcetypeassert // only entries are stored
			c.lru.Remove(e)
			delete(c.items, en.key)
		}
		e = prev
	}
}

// storeKey encodes key unambiguously: strings as they are, everything else
// as JSON, so composite keys can't collide and times are keyed by their
// instant, not by this process's monotonic clock reading.
func (c *Cache[K, V]) storeKey(key K) string {
	if s, ok := any(key).(string); ok {
		return c.name + ":" + s
	}
	b, err := json.Marshal(key)
	if err != nil {
		return c.name + ":" + fmt.Sprintf("%#v", key)
	}
	return c.name + ":" + string(b)
}

func (c *Cache[K, V]) count(hit bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if hit {
		c.stats.Hits++
	} else {
		c.stats.Misses++
	}
}

// Get returns the value for key if present and fresh. Store errors count
// as misses and are logged.
func (c *Cache[K, V]) Get(ctx context.Context, key K) (V, bool) {
	if c.store != nil {
		return c.getStore(ctx, key)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.getLocked(key)
}

func (c *Cache[K, V]) getStore(ctx context.Context, key K) (V, bool) {
	var v V
	if !c.cfg.Enabled {
		c.count(false)
		return v, false
	}
	raw, ok, err := c.store.Get(ctx, c.storeKey(key))
	if err != nil {
		c.log.WarnContext(ctx, "cache store get", "err", err)
	}
	if !ok || err != nil {
		c.count(false)
		return v, false
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		c.log.WarnContext(ctx, "cache value doesn't decode; treating as a miss", "err", err)
		c.count(false)
		return v, false
	}
	c.count(true)
	return v, true
}

func (c *Cache[K, V]) getLocked(key K) (V, bool) {
	var zero V
	if !c.cfg.Enabled {
		c.stats.Misses++
		return zero, false
	}
	e, ok := c.items[key]
	if !ok {
		c.stats.Misses++
		return zero, false
	}
	en := e.Value.(*entry[K, V]) //nolint:forcetypeassert // only entries are stored
	if !c.now().Before(en.expires) {
		c.lru.Remove(e)
		delete(c.items, key)
		c.stats.Misses++
		return zero, false
	}
	c.lru.MoveToFront(e)
	c.stats.Hits++
	return en.value, true
}

// Set stores value for key for the cache's TTL. Only a store can fail.
func (c *Cache[K, V]) Set(ctx context.Context, key K, value V) error {
	if c.store != nil {
		if !c.cfg.Enabled {
			return nil
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("cache %s: encoding value: %w", c.name, err)
		}
		return c.store.Set(ctx, c.storeKey(key), raw, c.cfg.TTL)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setLocked(key, value)
	return nil
}

func (c *Cache[K, V]) setLocked(key K, value V) {
	if !c.cfg.Enabled {
		return
	}
	expires := c.now().Add(c.cfg.TTL)
	if e, ok := c.items[key]; ok {
		en := e.Value.(*entry[K, V]) //nolint:forcetypeassert // only entries are stored
		en.value, en.expires = value, expires
		c.lru.MoveToFront(e)
		return
	}
	c.items[key] = c.lru.PushFront(&entry[K, V]{key: key, value: value, expires: expires})
	for c.lru.Len() > c.cfg.MaxEntries {
		oldest := c.lru.Back()
		c.lru.Remove(oldest)
		delete(c.items, oldest.Value.(*entry[K, V]).key) //nolint:forcetypeassert // only entries are stored
		c.stats.Evictions++
	}
}

// Delete removes key.
func (c *Cache[K, V]) Delete(ctx context.Context, key K) error {
	c.mu.Lock()
	c.forgetLoadsLocked(&key)
	c.mu.Unlock()
	if c.store != nil {
		return c.store.Delete(ctx, c.storeKey(key))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.items[key]; ok {
		c.lru.Remove(e)
		delete(c.items, key)
	}
	return nil
}

// Clear removes everything.
func (c *Cache[K, V]) Clear(ctx context.Context) error {
	c.mu.Lock()
	c.forgetLoadsLocked(nil)
	c.mu.Unlock()
	if c.store != nil {
		return c.store.Clear(ctx, c.name+":")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = map[K]*list.Element{}
	c.lru.Init()
	return nil
}

// Len is the number of entries in memory, expired ones not yet swept
// included (0 with a store).
func (c *Cache[K, V]) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lru.Len()
}

// Stats returns the counters.
func (c *Cache[K, V]) Stats() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.stats
	s.Entries = c.lru.Len()
	return s
}

// GetOrLoad returns the cached value or loads it. Concurrent callers for
// the same key wait for one load. The load runs on a context that isn't
// cancelled when the first caller gives up but keeps its deadline, so a
// loader that waits on ctx can't hang the key forever; each caller stops
// waiting when its own ctx ends. Errors are returned, not cached.
func (c *Cache[K, V]) GetOrLoad(ctx context.Context, key K, load func(ctx context.Context) (V, error)) (V, error) {
	if c.store != nil {
		if v, ok := c.getStore(ctx, key); ok {
			return v, nil
		}
	}
	c.mu.Lock()
	if c.store == nil {
		if v, ok := c.getLocked(key); ok {
			c.mu.Unlock()
			return v, nil
		}
	}
	cl, running := c.inflight[key]
	if !running {
		cl = &call[V]{done: make(chan struct{})}
		c.inflight[key] = cl
		c.stats.Loads++
		lctx, cancel := context.WithoutCancel(ctx), func() {}
		if d, ok := ctx.Deadline(); ok {
			lctx, cancel = context.WithDeadline(lctx, d)
		}
		go func() {
			defer cancel()
			c.load(lctx, key, cl, load)
		}()
	}
	c.mu.Unlock()
	select {
	case <-cl.done:
		return cl.value, cl.err
	case <-ctx.Done():
		var zero V
		return zero, ctx.Err()
	}
}

func (c *Cache[K, V]) load(ctx context.Context, key K, cl *call[V], load func(context.Context) (V, error)) {
	defer close(cl.done)
	func() {
		defer func() {
			if r := recover(); r != nil {
				cl.err = fmt.Errorf("cache: loader panicked: %v", r)
			}
		}()
		cl.value, cl.err = load(ctx)
	}()
	c.mu.Lock()
	if c.inflight[key] == cl {
		delete(c.inflight, key)
	}
	stale := cl.stale
	if cl.err == nil && !stale && c.store == nil {
		c.setLocked(key, cl.value)
	}
	c.mu.Unlock()
	if cl.err != nil || stale || c.store == nil {
		return
	}
	if err := c.Set(ctx, key, cl.value); err != nil {
		c.log.WarnContext(ctx, "cache store set", "err", err)
	}
	// A Delete or Clear between the check above and the Set: undo it.
	c.mu.Lock()
	stale = cl.stale
	c.mu.Unlock()
	if stale {
		if err := c.store.Delete(ctx, c.storeKey(key)); err != nil {
			c.log.WarnContext(ctx, "cache store delete", "err", err)
		}
	}
}

// forgetLoadsLocked marks in-flight loads stale, all of them or key's, so
// their values aren't cached and later calls load afresh.
func (c *Cache[K, V]) forgetLoadsLocked(key *K) {
	for k, cl := range c.inflight {
		if key == nil || k == *key {
			cl.stale = true
			delete(c.inflight, k)
		}
	}
}
