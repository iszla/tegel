//go:build integration

package webhooks_test

import (
	"testing"
	"time"

	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/modules/webhooks"
	"github.com/iszla/tegel/modules/webhooks/signature"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv(append(envFor(t), "TEGEL_DB_URL="+containers.Postgres(t))...))
	e := setupWith(t, app, postgres.New(app))
	tenanttest.Schema(t, e.db, "tegel_webhook_subscriptions", "tegel_webhook_deliveries", "tegel_webhook_attempts")
	ctx := in("acme")
	s, secret := e.subscribe(ctx, "user:anna", "task.*")
	e.subscribe(ctx, "user:bert", "*")
	e.recv.fail.Store(1)
	e.emit(ctx, webhooks.Event{Name: "task.updated", Sequence: 7})
	eventually(t, "delivered", func() bool {
		a := e.attempts(ctx, webhooks.AttemptFilter{Subscription: s.ID})
		return len(a) == 2 && a[0].Status == webhooks.Succeeded
	})
	got := e.recv.requests()
	if len(got) != 2 || signature.Verify(secret, got[1].header, got[1].body, time.Minute) != nil {
		t.Fatalf("%d requests", len(got))
	}
	id := got[0].header.Get(signature.HeaderID)
	e.must(e.hooks.Redeliver(ctx, id))
	eventually(t, "redelivered", func() bool { return len(e.attempts(ctx, webhooks.AttemptFilter{Delivery: id})) == 3 })
	e.must(e.hooks.Disable(ctx, s.ID))
	e.must(e.hooks.Enable(ctx, s.ID))
	if _, err := e.hooks.Update(ctx, s.ID, e.recv.URL, []string{"*"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.hooks.RotateSecret(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	e.now.Store(time.Now().Add(31 * 24 * time.Hour).UnixMilli())
	if n, err := e.hooks.Prune(ctx); err != nil || n != 4 {
		t.Fatalf("pruned %d %v", n, err)
	}
	e.must(e.hooks.Delete(ctx, s.ID))
}
