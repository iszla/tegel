// Package cachetest checks that a cache.Store behaves as the cache
// expects. Run it from every store's tests.
package cachetest

import (
	"context"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/cache"
)

// Run checks s. ttl expiry is checked with real time, so it takes a bit
// over a second.
func Run(t *testing.T, s cache.Store) {
	t.Helper()
	ctx := context.Background()
	if _, ok, err := s.Get(ctx, "ns:missing"); ok || err != nil {
		t.Fatalf("missing: %v %v", ok, err)
	}
	if err := s.Set(ctx, "ns:a", []byte("1"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := s.Get(ctx, "ns:a"); !ok || err != nil || string(v) != "1" {
		t.Fatalf("get: %q %v %v", v, ok, err)
	}
	if err := s.Set(ctx, "ns:a", []byte("2"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := s.Get(ctx, "ns:a"); string(v) != "2" {
		t.Fatalf("overwrite: %q", v)
	}
	if err := s.Delete(ctx, "ns:a"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Get(ctx, "ns:a"); ok {
		t.Fatal("deleted key present")
	}
	_ = s.Set(ctx, "ns:b", []byte("b"), time.Minute)
	_ = s.Set(ctx, "other:c", []byte("c"), time.Minute)
	if err := s.Clear(ctx, "ns:"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Get(ctx, "ns:b"); ok {
		t.Fatal("clear left a key")
	}
	if _, ok, _ := s.Get(ctx, "other:c"); !ok {
		t.Fatal("clear removed another namespace")
	}
	_ = s.Set(ctx, "ns:short", []byte("x"), time.Second)
	time.Sleep(1100 * time.Millisecond)
	if _, ok, _ := s.Get(ctx, "ns:short"); ok {
		t.Fatal("expired key present")
	}
}
