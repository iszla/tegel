package redis_test

import (
	"context"
	"strings"
	"testing"

	"github.com/iszla/tegel/modules/redis"
	"github.com/iszla/tegel/tegeltest"
)

func TestURLIsRequiredAndValidated(t *testing.T) {
	for env, want := range map[string]string{"": "url is required", "TEGEL_REDIS_URL=http://x": "url"} {
		app := tegeltest.New(t, tegeltest.WithEnv(env))
		redis.New(app)
		if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", env, err)
		}
	}
}

func TestKeyPrefix(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_REDIS_URL=redis://localhost:6379/0"))
	r := redis.New(app)
	if got := r.Key("cache", "products", "1"); got != app.Name()+":cache:products:1" {
		t.Fatalf("key %s", got)
	}
}
