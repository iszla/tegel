package ratelimit_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/ratelimit"
	"github.com/iszla/tegel/modules/ratelimit/ratelimittest"
	"github.com/iszla/tegel/tegeltest"
)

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

var ctx = context.Background()

func TestAllowRefillsAndReset(t *testing.T) {
	app := tegeltest.New(t)
	clk := &clock{now: time.Unix(1_700_000_000, 0)}
	l := ratelimit.New(app, "login", ratelimit.Rate{Limit: 3, Period: time.Minute}, ratelimit.WithClock(clk.Now))
	tegeltest.Start(t, app)

	for i := range 3 {
		if ok, _ := l.Allow(ctx, "alice"); !ok {
			t.Fatalf("attempt %d denied", i)
		}
	}
	ok, retry := l.Allow(ctx, "alice")
	if ok || retry <= 0 || retry > 20*time.Second {
		t.Fatalf("4th: ok=%v retry=%v", ok, retry)
	}
	if ok, _ := l.Allow(ctx, "bob"); !ok {
		t.Fatal("keys must be independent")
	}
	clk.Add(20 * time.Second)
	if ok, _ := l.Allow(ctx, "alice"); !ok {
		t.Fatal("token not refilled")
	}
	l.Allow(ctx, "alice")
	l.Reset(ctx, "alice")
	if ok, _ := l.Allow(ctx, "alice"); !ok {
		t.Fatal("reset did not clear")
	}
}

func TestConfigOverridesAndDisable(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_RATELIMIT_API_LIMIT=1", "TEGEL_RATELIMIT_OFF_ENABLED=false"))
	api := ratelimit.New(app, "api", ratelimit.Rate{Limit: 100, Period: time.Second})
	off := ratelimit.New(app, "off", ratelimit.Rate{Limit: 1, Period: time.Hour})
	tegeltest.Start(t, app)
	api.Allow(ctx, "k")
	if ok, _ := api.Allow(ctx, "k"); ok {
		t.Fatal("limit override ignored")
	}
	for range 5 {
		if ok, _ := off.Allow(ctx, "k"); !ok {
			t.Fatal("disabled limiter denied")
		}
	}
}

func TestInvalidConfig(t *testing.T) {
	app := tegeltest.New(t)
	ratelimit.New(app, "bad name", ratelimit.Rate{Limit: 1, Period: time.Second})
	ratelimit.New(app, "zero", ratelimit.Rate{})
	err := app.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "bad name") || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("err %v", err)
	}
}

func TestMiddlewareByIP(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_SERVER_TRUSTED_PROXIES=127.0.0.1"))
	l := ratelimit.New(app, "api", ratelimit.Rate{Limit: 2, Period: time.Hour})
	app.Routes(func(r chi.Router) {
		r.With(l.Middleware(ratelimit.ByIP)).Get("/x", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	})
	srv := tegeltest.Start(t, app)
	get := func(ip string) tegeltest.Response {
		req := srv.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("X-Forwarded-For", ip)
		return srv.Do(req)
	}
	get("203.0.113.1")
	get("203.0.113.1")
	res := get("203.0.113.1")
	if res.Status != http.StatusTooManyRequests || res.Header.Get("Retry-After") == "" || !strings.Contains(res.Header.Get("Content-Type"), "problem") {
		t.Fatalf("%d %v", res.Status, res.Header)
	}
	if res := get("203.0.113.2"); res.Status != http.StatusNoContent {
		t.Fatalf("other ip: %d", res.Status)
	}
}

func TestIdleKeysAreForgotten(t *testing.T) {
	app := tegeltest.New(t)
	clk := &clock{now: time.Unix(1_700_000_000, 0)}
	l := ratelimit.New(app, "x", ratelimit.Rate{Limit: 1, Period: time.Minute}, ratelimit.WithClock(clk.Now))
	tegeltest.Start(t, app)
	l.Allow(ctx, "a")
	if l.Len() != 1 {
		t.Fatal("not tracked")
	}
	clk.Add(2 * time.Minute)
	l.Sweep()
	if l.Len() != 0 {
		t.Fatalf("idle key kept: %d", l.Len())
	}
}

// gcraStore is a reference Store implementation for the suite.
type gcraStore struct {
	mu  sync.Mutex
	tat map[string]time.Time
}

func (s *gcraStore) Take(_ context.Context, key string, r ratelimit.Rate, now time.Time) (bool, time.Duration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	interval := r.Period / time.Duration(r.Limit)
	tat := s.tat[key]
	if tat.Before(now) {
		tat = now
	}
	newTat := tat.Add(interval)
	if allowAt := newTat.Add(-r.Period); allowAt.After(now) {
		return false, allowAt.Sub(now), nil
	}
	s.tat[key] = newTat
	return true, 0, nil
}

func (s *gcraStore) Reset(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tat, key)
	return nil
}

func TestConformanceSuite(t *testing.T) {
	ratelimittest.Run(t, &gcraStore{tat: map[string]time.Time{}})
}

type failingStore struct{}

func (failingStore) Take(context.Context, string, ratelimit.Rate, time.Time) (bool, time.Duration, error) {
	return false, 0, errors.New("down")
}
func (failingStore) Reset(context.Context, string) error { return errors.New("down") }

func TestStoreFailuresFailOpen(t *testing.T) {
	app := tegeltest.New(t)
	l := ratelimit.New(app, "x", ratelimit.Rate{Limit: 1, Period: time.Hour}, ratelimit.WithStore(failingStore{}))
	tegeltest.Start(t, app)
	for range 3 {
		if ok, _ := l.Allow(ctx, "k"); !ok {
			t.Fatal("store failure must allow")
		}
	}
}

func TestByIPGroupsIPv6By64(t *testing.T) {
	for addr, want := range map[string]string{
		"203.0.113.7:1234":                "203.0.113.7",
		"[2001:db8:1:2:aaaa::1]:443":      "2001:db8:1:2::/64",
		"[2001:db8:1:2:ffff:ffff::9]:443": "2001:db8:1:2::/64",
		"[::ffff:203.0.113.7]:80":         "203.0.113.7",
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = addr
		if got := ratelimit.ByIP(r); got != want {
			t.Errorf("%s: %s, want %s", addr, got, want)
		}
	}
}

// A full table first forgets idle keys, so a burst of new clients after a
// quiet period doesn't push everyone into one shared bucket.
func TestFullTableForgetsIdleKeysFirst(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_RATELIMIT_X_MAX_KEYS=2"))
	clk := &clock{now: time.Unix(1_700_000_000, 0)}
	l := ratelimit.New(app, "x", ratelimit.Rate{Limit: 1, Period: time.Minute}, ratelimit.WithClock(clk.Now))
	tegeltest.Start(t, app)
	l.Allow(ctx, "a")
	l.Allow(ctx, "b")
	clk.Add(2 * time.Minute)
	if ok, _ := l.Allow(ctx, "c"); !ok {
		t.Fatal("c refused")
	}
	if ok, _ := l.Allow(ctx, "d"); !ok {
		t.Fatal("d shares c's bucket")
	}
}

// Keys outside a full table share one overflow bucket, which still allows
// only Limit per Period: sweeping the table must not refill it.
func TestFullTableOverflowKeepsLimitPerPeriod(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_RATELIMIT_X_MAX_KEYS=10"))
	clk := &clock{now: time.Unix(1_700_000_000, 0)}
	l := ratelimit.New(app, "x", ratelimit.Rate{Limit: 5, Period: time.Hour}, ratelimit.WithClock(clk.Now))
	tegeltest.Start(t, app)
	live := func() {
		for i := range 10 {
			l.Allow(ctx, fmt.Sprint("k", i))
		}
	}
	live()
	allowed := 0
	for range 60 {
		live()
		for range 10 {
			if ok, _ := l.Allow(ctx, "victim"); ok {
				allowed++
			}
		}
		clk.Add(time.Second)
	}
	if allowed > 5 {
		t.Fatalf("overflow key allowed %d times in a minute, limit 5/hour", allowed)
	}
}

// An App may be started again after Stop; each run gets its own sweeper.
func TestRestartAfterStop(t *testing.T) {
	app := tegeltest.New(t)
	ratelimit.New(app, "restart", ratelimit.Rate{Limit: 5, Period: time.Hour})
	for i := range 2 {
		if err := app.Start(ctx); err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("stop %d panicked: %v", i, r)
				}
			}()
			if err := app.Stop(ctx); err != nil {
				t.Fatalf("stop %d: %v", i, err)
			}
		}()
	}
}
