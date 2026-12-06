//go:build integration

package local_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/iszla/tegel/modules/auth/local"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+containers.Postgres(t)))
	d := postgres.New(app)
	migrate.New(app, d, migrate.MustMerge(local.Migrations))
	users := local.New(app, d)
	tegeltest.Start(t, app)

	var wg sync.WaitGroup
	var mu sync.Mutex
	oks := 0
	for i := range 5 {
		wg.Go(func() {
			_, err := users.Setup(ctx, local.NewUser{Username: "admin" + string(rune('a'+i)), Password: "first admin pw"})
			if err != nil && !errors.Is(err, local.ErrSetupDone) {
				t.Error(err)
			}
			if err == nil {
				mu.Lock()
				oks++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if oks != 1 {
		t.Fatalf("%d setups succeeded", oks)
	}
	u, err := users.Create(ctx, local.NewUser{Username: "pg", Password: "postgres pw", Roles: []string{"a", "b"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.Create(ctx, local.NewUser{Username: "PG", Password: "postgres pw"}); !errors.Is(err, local.ErrUsernameTaken) {
		t.Fatalf("dup: %v", err)
	}
	if err := users.SetDisabled(ctx, u.ID, true); err != nil {
		t.Fatal(err)
	}
	if p, err := users.Verify(ctx, "pg", "postgres pw"); err == nil {
		t.Fatalf("disabled verified: %+v", p)
	}
}
