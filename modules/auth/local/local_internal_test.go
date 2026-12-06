package local

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
)

// Each argon2 check takes 19 MiB, so a flood of logins with random
// usernames mustn't run them all at once: hash_concurrency bounds them, and
// a request that can't get a slot before its context ends is unavailable.
func TestPasswordChecksAreBounded(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_AUTH_LOCAL_HASH_CONCURRENCY=2"))
	database := sqlite.New(app, sqlite.WithPath(t.TempDir()+"/app.db"))
	migrate.New(app, database, migrate.MustMerge(Migrations))
	u := New(app, database)
	tegeltest.Start(t, app)

	var running, peak atomic.Int32
	release := make(chan struct{})
	u.checkPassword = func(hash, password string) (bool, bool, error) {
		n := running.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		<-release
		running.Add(-1)
		return CheckPassword(hash, password)
	}
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() { _, _ = u.Verify(context.Background(), fmt.Sprintf("nobody%d", i), "pw") })
	}
	deadline := time.Now().Add(5 * time.Second)
	for running.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	late := make(chan error, 1)
	go func() { _, err := u.Verify(ctx, "late", "pw"); late <- err }()
	select {
	case err := <-late:
		if !errors.Is(err, auth.ErrUnavailable) {
			t.Errorf("no slot before the deadline: %v", err)
		}
	case <-time.After(time.Second):
		t.Error("a request without a slot kept waiting past its deadline")
	}
	close(release)
	wg.Wait()
	if p := peak.Load(); p != 2 {
		t.Errorf("peak concurrent checks %d, want 2", p)
	}
}
