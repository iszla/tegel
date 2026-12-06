package ratelimit

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/tegeltest"
)

// Keys often come from the request (a username), so the limiter must not
// keep attacker-sized strings for a whole period.
func TestLongKeysAreStoredBounded(t *testing.T) {
	app := tegeltest.New(t)
	l := New(app, "x", Rate{Limit: 1, Period: time.Hour})
	tegeltest.Start(t, app)
	ctx := context.Background()

	a := "user:" + strings.Repeat("a", 1<<20)
	b := a + "b"
	if ok, _ := l.Allow(ctx, a); !ok {
		t.Fatal("a refused")
	}
	if ok, _ := l.Allow(ctx, b); !ok {
		t.Fatal("long keys with a shared prefix share a bucket")
	}
	if ok, _ := l.Allow(ctx, a); ok {
		t.Fatal("long key not limited")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for k := range l.keys {
		if len(k) > maxKeyLen {
			t.Errorf("stored key of %d bytes", len(k))
		}
	}
}
