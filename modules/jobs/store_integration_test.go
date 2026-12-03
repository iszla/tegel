//go:build integration

package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestPostgresLeases(t *testing.T) {
	dsn := containers.Postgres(t)
	var stores []*jobs.SQLStore
	for range 2 {
		app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+dsn))
		s := jobs.NewSQLStore(postgres.New(app))
		jobs.New(app, jobs.WithStore(s))
		tegeltest.Start(t, app)
		stores = append(stores, s)
	}
	ctx, now := context.Background(), time.Now()
	if ok, err := stores[0].Acquire(ctx, "k", "a", now, now.Add(time.Minute)); !ok || err != nil {
		t.Fatalf("first: %v %v", ok, err)
	}
	if ok, _ := stores[1].Acquire(ctx, "k", "b", now, now.Add(time.Minute)); ok {
		t.Fatal("held lease taken")
	}
	if ok, _ := stores[0].Acquire(ctx, "k", "a", now, now.Add(2*time.Minute)); !ok {
		t.Fatal("renew failed")
	}
	if ok, _ := stores[1].Acquire(ctx, "k", "b", now.Add(3*time.Minute), now.Add(4*time.Minute)); !ok {
		t.Fatal("expired lease not taken")
	}
	if err := stores[0].Release(ctx, "k", "a"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := stores[0].Acquire(ctx, "k", "a", now.Add(3*time.Minute), now.Add(4*time.Minute)); ok {
		t.Fatal("release by non-holder freed the lease")
	}
}
