//go:build integration

package redis_test

import (
	"testing"

	"github.com/iszla/tegel/modules/cache/cachetest"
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
