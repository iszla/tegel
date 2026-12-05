//go:build integration

package redis_test

import (
	"context"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/cache/cachetest"
	"github.com/iszla/tegel/modules/ratelimit"
	"github.com/iszla/tegel/modules/ratelimit/ratelimittest"
	"github.com/iszla/tegel/modules/redis"
	"github.com/iszla/tegel/modules/session/sessiontest"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func start(t *testing.T) *redis.Redis {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_REDIS_URL="+containers.Redis(t)))
	r := redis.New(app)
	tegeltest.Start(t, app)
	return r
}

func TestCacheStore(t *testing.T)   { cachetest.Run(t, redis.NewCacheStore(start(t))) }
func TestRateStore(t *testing.T)    { ratelimittest.Run(t, redis.NewRateStore(start(t))) }
func TestSessionStore(t *testing.T) { sessiontest.Run(t, redis.NewSessionStore(start(t))) }

// A rate key lives no longer than its bucket takes to refill.
func TestRateKeysExpireWithinThePeriod(t *testing.T) {
	r := start(t)
	s := redis.NewRateStore(r)
	ctx := context.Background()
	rate := ratelimit.Rate{Limit: 5, Period: time.Minute}
	if ok, _, err := s.Take(ctx, "ttl", rate, time.Now()); !ok || err != nil {
		t.Fatalf("take: %v %v", ok, err)
	}
	ttl, err := r.Client().PTTL(ctx, r.Key("ttl")).Result()
	if err != nil || ttl <= 0 || ttl > time.Minute {
		t.Fatalf("ttl %v %v", ttl, err)
	}
}
