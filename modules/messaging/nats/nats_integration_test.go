//go:build integration

package nats_test

import (
	"context"
	"testing"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/messaging"
	"github.com/iszla/tegel/modules/messaging/messagingtest"
	"github.com/iszla/tegel/modules/messaging/nats"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestConformance(t *testing.T) {
	url := containers.NATS(t)
	messagingtest.Run(t, func(t *testing.T, env ...string) (*core.App, *messaging.Bus) {
		app := tegeltest.New(t, tegeltest.WithEnv(append(env, "TEGEL_NATS_URL="+url)...))
		return app, messaging.New(app, nats.New(app))
	})
}

func TestReadinessFollowsConnection(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_NATS_URL="+containers.NATS(t)))
	messaging.New(app, nats.New(app))
	srv := tegeltest.Start(t, app)
	if res := srv.GetManagement("/health/ready"); res.Status != 200 {
		t.Fatalf("%+v", res)
	}
	_ = app.Stop(context.Background())
}
