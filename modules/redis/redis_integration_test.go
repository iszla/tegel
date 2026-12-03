//go:build integration

package redis_test

import (
	"context"
	"testing"

	"github.com/iszla/tegel/core/health"
	"github.com/iszla/tegel/modules/redis"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestConnects(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_REDIS_URL="+containers.Redis(t)))
	r := redis.New(app)
	tegeltest.Start(t, app)
	ctx := context.Background()
	if err := r.Client().Set(ctx, r.Key("k"), "v", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if rep := app.Health().Ready(ctx); rep.Status != health.Up {
		t.Fatalf("%+v", rep)
	}
}
