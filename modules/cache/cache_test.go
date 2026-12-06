package cache_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/cache"
	"github.com/iszla/tegel/modules/cache/cachetest"
	"github.com/iszla/tegel/tegeltest"
)

var ctx = context.Background()

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func TestTTLAndLRU(t *testing.T) {
	app := tegeltest.New(t)
	clk := &clock{now: time.Unix(1_700_000_000, 0)}
	c := cache.New[string, int](app, "nums", cache.TTL(time.Minute), cache.MaxEntries(2), cache.WithClock(clk.Now))
	tegeltest.Start(t, app)

	_ = c.Set(ctx, "a", 1)
	_ = c.Set(ctx, "b", 2)
	if v, ok := c.Get(ctx, "a"); !ok || v != 1 { // a is now most recent
		t.Fatal("a missing")
	}
	_ = c.Set(ctx, "c", 3) // evicts b, the least recently used
	if _, ok := c.Get(ctx, "b"); ok {
		t.Fatal("LRU entry not evicted")
	}
	if c.Len() != 2 {
		t.Fatalf("len %d", c.Len())
	}
	clk.Add(61 * time.Second)
	if _, ok := c.Get(ctx, "a"); ok {
		t.Fatal("expired entry returned")
	}
	_ = c.Set(ctx, "d", 4)
	_ = c.Delete(ctx, "d")
	if _, ok := c.Get(ctx, "d"); ok {
		t.Fatal("deleted entry returned")
	}
	_ = c.Set(ctx, "e", 5)
	_ = c.Clear(ctx)
	if c.Len() != 0 {
		t.Fatal("clear")
	}
	st := c.Stats()
	if st.Hits != 1 || st.Misses != 3 || st.Evictions != 1 {
		t.Fatalf("stats %+v", st)
	}
}

func TestGetOrLoadSharesOneLoad(t *testing.T) {
	app := tegeltest.New(t)
	c := cache.New[string, string](app, "products", cache.TTL(time.Minute))
	tegeltest.Start(t, app)
	var loads atomic.Int32
	release := make(chan struct{})
	load := func(ctx context.Context) (string, error) {
		loads.Add(1)
		<-release
		return "dune", ctx.Err()
	}
	var wg sync.WaitGroup
	results := make([]string, 10)
	for i := range 10 {
		wg.Go(func() {
			v, err := c.GetOrLoad(ctx, "1", load)
			if err != nil {
				t.Error(err)
			}
			results[i] = v
		})
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if loads.Load() != 1 {
		t.Fatalf("%d loads", loads.Load())
	}
	for _, r := range results {
		if r != "dune" {
			t.Fatalf("results %v", results)
		}
	}
	if _, err := c.GetOrLoad(ctx, "1", func(context.Context) (string, error) { t.Fatal("cached value reloaded"); return "", nil }); err != nil {
		t.Fatal(err)
	}
}

func TestErrorsAreNotCachedAndWaitersCanGiveUp(t *testing.T) {
	app := tegeltest.New(t)
	c := cache.New[int, int](app, "x")
	tegeltest.Start(t, app)
	if _, err := c.GetOrLoad(ctx, 1, func(context.Context) (int, error) { return 0, errors.New("down") }); err == nil {
		t.Fatal("expected error")
	}
	if v, err := c.GetOrLoad(ctx, 1, func(context.Context) (int, error) { return 7, nil }); err != nil || v != 7 {
		t.Fatalf("%d %v", v, err)
	}

	slow := make(chan struct{})
	defer close(slow)
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	_, err := c.GetOrLoad(short, 2, func(context.Context) (int, error) { <-slow; return 1, nil })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
}

func TestConfigOverridesAndDisable(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_CACHE_X_MAX_ENTRIES=1", "TEGEL_CACHE_OFF_ENABLED=false"))
	x := cache.New[int, int](app, "x", cache.MaxEntries(100))
	off := cache.New[int, int](app, "off")
	tegeltest.Start(t, app)
	_ = x.Set(ctx, 1, 1)
	_ = x.Set(ctx, 2, 2)
	if x.Len() != 1 {
		t.Fatalf("max_entries override ignored: %d", x.Len())
	}
	_ = off.Set(ctx, 1, 1)
	if _, ok := off.Get(ctx, 1); ok {
		t.Fatal("disabled cache stored")
	}
	var loads int
	for range 2 {
		_, _ = off.GetOrLoad(ctx, 1, func(context.Context) (int, error) { loads++; return 1, nil })
	}
	if loads != 2 {
		t.Fatalf("disabled cache must load every time: %d", loads)
	}
}

func TestInvalidName(t *testing.T) {
	app := tegeltest.New(t)
	cache.New[int, int](app, "Bad-Name")
	if err := app.Start(ctx); err == nil || !strings.Contains(err.Error(), "Bad-Name") {
		t.Fatalf("err %v", err)
	}
}

type mapStore struct {
	mu  sync.Mutex
	m   map[string][]byte
	exp map[string]time.Time
}

func (s *mapStore) Get(_ context.Context, k string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().After(s.exp[k]) {
		return nil, false, nil
	}
	v, ok := s.m[k]
	return v, ok, nil
}

func (s *mapStore) Set(_ context.Context, k string, v []byte, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[k], s.exp[k] = v, time.Now().Add(ttl)
	return nil
}

func (s *mapStore) Delete(_ context.Context, k string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, k)
	return nil
}

func (s *mapStore) Clear(_ context.Context, prefix string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.m {
		if strings.HasPrefix(k, prefix) {
			delete(s.m, k)
		}
	}
	return nil
}

func newMapStore() *mapStore { return &mapStore{m: map[string][]byte{}, exp: map[string]time.Time{}} }

func TestConformanceSuiteOnAMapStore(t *testing.T) {
	cachetest.Run(t, newMapStore())
}

type product struct {
	Title string `json:"title"`
}

func TestStoreBackedCacheSharesEntriesBetweenInstances(t *testing.T) {
	store := newMapStore()
	var caches []*cache.Cache[int, product]
	for range 2 {
		app := tegeltest.New(t)
		caches = append(caches, cache.New[int, product](app, "products", cache.WithStore(store)))
		tegeltest.Start(t, app)
	}
	if err := caches[0].Set(ctx, 1, product{Title: "Kettle"}); err != nil {
		t.Fatal(err)
	}
	if b, ok := caches[1].Get(ctx, 1); !ok || b.Title != "Kettle" {
		t.Fatalf("shared get: %+v %v", b, ok)
	}
	if _, ok := store.m["products:1"]; !ok {
		t.Fatalf("store keys %v", store.m)
	}
	v, err := caches[1].GetOrLoad(ctx, 2, func(context.Context) (product, error) { return product{Title: "Teapot"}, nil })
	if err != nil || v.Title != "Teapot" {
		t.Fatal(err)
	}
	if b, ok := caches[0].Get(ctx, 2); !ok || b.Title != "Teapot" {
		t.Fatal("loaded value not stored")
	}
	_ = caches[0].Clear(ctx)
	if _, ok := caches[1].Get(ctx, 1); ok {
		t.Fatal("clear")
	}
}

type searchKey struct{ Category, Query string }

// Composite keys must not collide in a store: in memory they compare by Go
// equality, and a store must keep them just as distinct.
func TestStoreKeepsCompositeKeysDistinct(t *testing.T) {
	app := tegeltest.New(t)
	c := cache.New[searchKey, string](app, "search", cache.WithStore(newMapStore()))
	tegeltest.Start(t, app)
	if err := c.Set(ctx, searchKey{"home garden", "tools"}, "A"); err != nil {
		t.Fatal(err)
	}
	if v, ok := c.Get(ctx, searchKey{"home", "garden tools"}); ok {
		t.Fatalf("got %q for a different key", v)
	}
	if v, ok := c.Get(ctx, searchKey{"home garden", "tools"}); !ok || v != "A" {
		t.Fatalf("got %q %v for the same key", v, ok)
	}
}

// Times are keyed by their instant, so replicas (each with its own
// monotonic clock reading) find each other's entries.
func TestStoreKeysTimesWithoutMonotonicReading(t *testing.T) {
	store := newMapStore()
	app := tegeltest.New(t)
	c := cache.New[time.Time, string](app, "days", cache.WithStore(store))
	tegeltest.Start(t, app)
	now := time.Now()
	if err := c.Set(ctx, now, "A"); err != nil {
		t.Fatal(err)
	}
	if v, ok := c.Get(ctx, now.Round(0)); !ok || v != "A" {
		t.Fatalf("got %q %v; store keys %v", v, ok, store.m)
	}
}

// A Delete or Clear during a load wins: the load read the old data, so its
// value isn't cached, and the next GetOrLoad loads afresh.
func TestDeleteDuringLoadWins(t *testing.T) {
	for _, op := range []string{"delete", "clear"} {
		app := tegeltest.New(t)
		c := cache.New[string, string](app, "products", cache.TTL(time.Minute))
		tegeltest.Start(t, app)
		started, release := make(chan struct{}), make(chan struct{})
		done := make(chan string)
		go func() {
			v, _ := c.GetOrLoad(ctx, "1", func(context.Context) (string, error) {
				close(started)
				<-release
				return "old", nil
			})
			done <- v
		}()
		<-started
		if op == "delete" {
			_ = c.Delete(ctx, "1")
		} else {
			_ = c.Clear(ctx)
		}
		fresh, err := c.GetOrLoad(ctx, "1", func(context.Context) (string, error) { return "new", nil })
		if err != nil || fresh != "new" {
			t.Fatalf("%s: load after it got %q %v", op, fresh, err)
		}
		close(release)
		<-done
		if v, ok := c.Get(ctx, "1"); !ok || v != "new" {
			t.Fatalf("%s: cached %q %v", op, v, ok)
		}
	}
}

// A load keeps the first caller's deadline, so a loader that waits on ctx
// ends and the key loads afresh instead of staying stuck behind it.
func TestGetOrLoadKeepsTheCallersDeadline(t *testing.T) {
	app := tegeltest.New(t)
	c := cache.New[string, int](app, "hung")
	tegeltest.Start(t, app)

	release := make(chan struct{})
	defer close(release)
	first, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	_, err := c.GetOrLoad(first, "k", func(ctx context.Context) (int, error) {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-release:
			return 0, nil
		}
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first call: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		v, err := c.GetOrLoad(short, "k", func(context.Context) (int, error) { return 7, nil })
		cancel()
		if err == nil && v == 7 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("key still stuck behind the hung load: %v (v=%d)", err, v)
		}
	}
}
