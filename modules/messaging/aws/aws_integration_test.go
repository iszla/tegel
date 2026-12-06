//go:build integration

package aws_test

import (
	"testing"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/messaging"
	"github.com/iszla/tegel/modules/messaging/aws"
	"github.com/iszla/tegel/modules/messaging/messagingtest"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestConformance(t *testing.T) {
	endpoint := containers.AWS(t)
	messagingtest.Run(t, func(t *testing.T, env ...string) (*core.App, *messaging.Bus) {
		app := tegeltest.New(t, tegeltest.WithEnv(append(env,
			"TEGEL_AWS_MESSAGING_REGION=eu-north-1",
			"TEGEL_AWS_MESSAGING_ACCOUNT_ID=000000000000",
			"TEGEL_AWS_MESSAGING_ENDPOINT="+endpoint,
			// SQS redelivers a nacked message only after its visibility
			// timeout, so keep it short. It must still outlast the handler
			// budget (4 × 500ms + 0.7s of backoff with the default
			// retries), or the bus refuses to start.
			"TEGEL_AWS_MESSAGING_VISIBILITY_TIMEOUT=3s",
			"TEGEL_MESSAGING_HANDLER_TIMEOUT=500ms",
		)...))
		return app, messaging.New(app, aws.New(app))
	})
}
