//go:build integration

package jobs_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/jobs"
	"github.com/iszla/tegel/modules/migrate"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestPostgresLeases(t *testing.T) {
	dsn := containers.Postgres(t)
	var stores []*jobs.SQLStore
	for range 2 {
		app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+dsn))
		d := postgres.New(app)
		migrate.New(app, d, migrate.MustMerge(jobs.Migrations))
		s := jobs.NewSQLStore(d)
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

func TestPostgresQueue(t *testing.T) {
	dsn := containers.Postgres(t)
	var mu sync.Mutex
	seen := map[string]int{}
	var queues []*jobs.Queue[mail]
	var envs []*queueEnv
	for range 2 {
		app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_DB_URL="+dsn))
		e := &queueEnv{t: t, app: app, db: postgres.New(app)}
		migrate.New(app, e.db, migrate.MustMerge(jobs.Migrations))
		e.jobs = jobs.New(app, jobs.WithTenant(lookupTenant, withTenant))
		queues = append(queues, jobs.NewQueue(e.jobs, e.db, "send", func(_ context.Context, it jobs.Item[mail]) error {
			mu.Lock()
			seen[it.ID]++
			n := seen[it.ID]
			mu.Unlock()
			if it.Args.To == "flaky" && n < 2 {
				return errors.New("again")
			}
			return nil
		}, append(fastQueue, jobs.Concurrency(3))...))
		tegeltest.Start(t, app)
		envs = append(envs, e)
	}
	ctx := withTenant(context.Background(), "acme")
	for i := range 40 {
		envs[i%2].enqueue(ctx, queues[i%2], mail{})
	}
	envs[0].enqueue(ctx, queues[0], mail{To: "flaky"})
	later := jobs.At(time.Now().Add(time.Hour))
	if a, b := envs[0].enqueue(ctx, queues[0], mail{}, jobs.Key("k"), later), envs[1].enqueue(ctx, queues[1], mail{}, jobs.Key("k"), later); a != b {
		t.Fatalf("dedup: %s and %s", a, b)
	}
	eventually(t, "all done", func() bool { s, _ := queues[0].Stats(ctx); return s.Done == 41 && s.Pending == 1 })
	mu.Lock()
	defer mu.Unlock()
	retried := 0
	for _, n := range seen {
		if n == 2 {
			retried++
		} else if n != 1 {
			t.Errorf("ran %d times", n)
		}
	}
	if retried != 1 || len(seen) != 41 {
		t.Fatalf("%d items, %d retried", len(seen), retried)
	}
}
