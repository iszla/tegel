//go:build integration

package totp_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/auth/totp"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/keyring"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestPostgresConcurrentCodeIsAcceptedOnce(t *testing.T) {
	key, _ := keyring.GenerateKey()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t), "TEGEL_KEYRING_KEYS=k1="+key))
	c := &clock{t: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)}
	d := postgres.New(app)
	migrate.New(app, d, migrate.MustMerge(totp.Migrations))
	tp := totp.New(app, d, keyring.New(app), totp.WithClock(c.now))
	tegeltest.Start(t, app)

	secret, codes := enroll(t, tp, c)
	if _, err := tp.Begin(ctx, "usr_1", "again"); err != nil { // upsert path
		t.Fatal(err)
	}
	code := codeAt(t, secret, c.now())
	var ok atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := tp.Verify(ctx, "usr_1", code); err == nil {
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Fatalf("code accepted %d times", ok.Load())
	}
	if res, err := tp.Verify(ctx, "usr_1", codes[0]); err != nil || res.RecoveryLeft != 9 {
		t.Fatalf("recovery: %+v %v", res, err)
	}
}
