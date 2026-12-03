package nats_test

import (
	"context"
	"strings"
	"testing"

	"github.com/iszla/tegel/modules/messaging"
	"github.com/iszla/tegel/modules/messaging/nats"
	"github.com/iszla/tegel/tegeltest"
)

func TestInvalidConfig(t *testing.T) {
	for env, want := range map[string]string{
		"TEGEL_NATS_URL=":              "url",
		"TEGEL_NATS_ACK_WAIT=0s":       "ack_wait",
		"TEGEL_NATS_SUBSCRIBERS=0":     "subscribers",
		"TEGEL_NATS_STREAM_PREFIX=a.b": "stream_prefix",
	} {
		app := tegeltest.New(t, tegeltest.WithEnv(env))
		nats.New(app)
		if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v", env, err)
		}
	}
}

func TestUnreachableServerFailsStart(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_NATS_URL=nats://127.0.0.1:1", "TEGEL_NATS_CONNECT_TIMEOUT=200ms"))
	messaging.New(app, nats.New(app))
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "nats") {
		t.Fatalf("err %v", err)
	}
}

func TestStreamNames(t *testing.T) {
	for topic, want := range map[string]string{"orders.created": "orders_created", "a*b>c": "a_b_c", "plain": "plain"} {
		if got := nats.StreamName("", topic); got != want {
			t.Errorf("%s: %s", topic, got)
		}
	}
	if got := nats.StreamName("shop", "orders.created"); got != "shop_orders_created" {
		t.Errorf("prefixed: %s", got)
	}
}
