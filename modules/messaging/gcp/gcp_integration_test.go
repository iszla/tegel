//go:build integration

package gcp_test

import (
	"crypto/rand"
	"strings"
	"testing"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/messaging"
	"github.com/iszla/tegel/modules/messaging/gcp"
	"github.com/iszla/tegel/modules/messaging/messagingtest"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestConformance(t *testing.T) {
	host := containers.PubSub(t)
	messagingtest.Run(t, func(t *testing.T, env ...string) (*core.App, *messaging.Bus) {
		project := "p" + strings.ToLower(rand.Text()[:12])
		app := tegeltest.New(t, tegeltest.WithEnv(append(env, "TEGEL_GCP_PUBSUB_PROJECT_ID="+project, "TEGEL_GCP_PUBSUB_EMULATOR_HOST="+host)...))
		return app, messaging.New(app, gcp.New(app))
	})
}
