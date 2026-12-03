// Package ratelimittest checks that a ratelimit.Store behaves like the
// built-in buckets. Run it from every store's tests.
package ratelimittest

import (
	"context"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/ratelimit"
)

// Run checks s with a simulated clock.
func Run(t *testing.T, s ratelimit.Store) {
	t.Helper()
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	r := ratelimit.Rate{Limit: 3, Period: time.Minute}
	for i := range 3 {
		if ok, _, err := s.Take(ctx, "k", r, now); !ok || err != nil {
			t.Fatalf("event %d: %v %v", i, ok, err)
		}
	}
	ok, retry, err := s.Take(ctx, "k", r, now)
	if ok || err != nil || retry <= 0 || retry > 20*time.Second {
		t.Fatalf("4th: ok=%v retry=%v err=%v", ok, retry, err)
	}
	if ok, _, _ := s.Take(ctx, "other", r, now); !ok {
		t.Fatal("keys must be independent")
	}
	if ok, _, _ := s.Take(ctx, "k", r, now.Add(20*time.Second)); !ok {
		t.Fatal("not refilled after one interval")
	}
	if ok, _, _ := s.Take(ctx, "k", r, now.Add(20*time.Second)); ok {
		t.Fatal("refilled more than one token")
	}
	if err := s.Reset(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if ok, _, _ := s.Take(ctx, "k", r, now.Add(20*time.Second)); !ok {
			t.Fatalf("after reset, event %d denied", i)
		}
	}
	// a long pause refills to the burst, not beyond
	later := now.Add(time.Hour)
	for i := range 3 {
		if ok, _, _ := s.Take(ctx, "k", r, later); !ok {
			t.Fatalf("after pause, event %d denied", i)
		}
	}
	if ok, _, _ := s.Take(ctx, "k", r, later); ok {
		t.Fatal("burst exceeded the limit")
	}
}
