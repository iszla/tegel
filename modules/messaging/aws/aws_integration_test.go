//go:build integration

package aws_test

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ThreeDotsLabs/watermill/message"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/messaging"
	"github.com/iszla/tegel/modules/messaging/aws"
	"github.com/iszla/tegel/modules/messaging/messagingtest"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func newApp(t *testing.T, endpoint string, env ...string) *core.App {
	return tegeltest.New(t, tegeltest.WithEnv(append(env,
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
}

func TestConformance(t *testing.T) {
	endpoint := containers.AWS(t)
	messagingtest.Run(t, func(t *testing.T, env ...string) (*core.App, *messaging.Bus) {
		app := newApp(t, endpoint, env...)
		return app, messaging.New(app, aws.New(app))
	})
}

// SQS counts receives, so the poison decision survives a restart (and
// replicas sharing the queue), where an in-process count starts over.
func TestDeliveryCountSurvivesARestart(t *testing.T) {
	endpoint := containers.AWS(t)
	tp := "tegel_restart_" + strings.ToLower(rand.Text()[:10])
	env := []string{"TEGEL_MESSAGING_RETRY_MAX_RETRIES=0", "TEGEL_MESSAGING_MAX_DELIVERIES=2", "TEGEL_MESSAGING_POISON_TOPIC=" + tp + "_poison"}
	start := func() (*core.App, *messaging.Bus, *atomic.Int32, chan string) {
		app := newApp(t, endpoint, env...)
		bus := messaging.New(app, aws.New(app))
		attempts := new(atomic.Int32)
		bus.Handle("broken", tp, func(*message.Message) error {
			attempts.Add(1)
			return errors.New("always fails")
		})
		poisoned := make(chan string, 1)
		bus.Handle("poison-watcher", tp+"_poison", func(m *message.Message) error {
			poisoned <- string(m.Payload)
			return nil
		})
		tegeltest.Start(t, app)
		return app, bus, attempts, poisoned
	}
	app, bus, attempts, _ := start()
	if err := bus.Publish(context.Background(), tp, messaging.NewMessage([]byte("f"))); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Second); attempts.Load() == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("never delivered")
		}
	}
	_ = app.Stop(context.Background())

	_, _, attempts, poisoned := start()
	select {
	case got := <-poisoned:
		if got != "f" {
			t.Fatalf("poisoned %q", got)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("timed out")
	}
	if n := attempts.Load(); n != 1 {
		t.Fatalf("%d deliveries after the restart, want 1 (the second of 2)", n)
	}
}
