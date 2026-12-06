// Package messagingtest checks that a messaging backend behaves like the
// others. Backend modules run it against a real broker.
package messagingtest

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
	"github.com/iszla/tegel/tegeltest"
)

// NewBus returns an app (not started) and its bus on the backend under
// test, with env added to the app's environment.
type NewBus func(t *testing.T, env ...string) (*core.App, *messaging.Bus)

type event struct {
	N int `json:"n"`
}

// Run runs the conformance tests. Each subtest uses fresh topics.
func Run(t *testing.T, newBus NewBus) {
	t.Helper()
	t.Run("RoundTripWithMetadata", func(t *testing.T) { roundTrip(t, newBus) })
	t.Run("EveryHandlerGetsEveryMessage", func(t *testing.T) { fanOut(t, newBus) })
	t.Run("NackedMessagesAreRedelivered", func(t *testing.T) { redelivery(t, newBus) })
	t.Run("MessagesThatKeepFailingArePoisoned", func(t *testing.T) { poisoned(t, newBus) })
}

func topic(name string) string {
	return "tegel_" + name + "_" + strings.ToLower(rand.Text()[:10])
}

func wait[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(30 * time.Second):
		t.Fatal("timed out waiting for a message")
	}
	var zero T
	return zero
}

func roundTrip(t *testing.T, newBus NewBus) {
	app, bus := newBus(t)
	tp := topic("orders.created")
	got := make(chan *message.Message, 1)
	bus.Handle("receiver", tp, func(m *message.Message) error {
		got <- m
		return nil
	})
	tegeltest.Start(t, app)

	m := message.NewMessage("id-1", []byte(`{"n":1}`))
	m.Metadata.Set("tenant", "acme")
	if err := bus.Publish(context.Background(), tp, m); err != nil {
		t.Fatal(err)
	}
	r := wait(t, got)
	if string(r.Payload) != `{"n":1}` || r.Metadata.Get("tenant") != "acme" || r.UUID != "id-1" {
		t.Fatalf("received %s %s %v", r.UUID, r.Payload, r.Metadata)
	}
}

func fanOut(t *testing.T, newBus NewBus) {
	app, bus := newBus(t)
	tp := topic("fanout")
	a, b := make(chan event, 1), make(chan event, 1)
	messaging.HandleJSON(bus, "a", tp, func(_ context.Context, e event) error { a <- e; return nil })
	messaging.HandleJSON(bus, "b", tp, func(_ context.Context, e event) error { b <- e; return nil })
	tegeltest.Start(t, app)
	if err := bus.PublishJSON(context.Background(), tp, event{N: 7}); err != nil {
		t.Fatal(err)
	}
	if wait(t, a).N != 7 || wait(t, b).N != 7 {
		t.Fatal("wrong payload")
	}
}

func redelivery(t *testing.T, newBus NewBus) {
	app, bus := newBus(t, "TEGEL_MESSAGING_RETRY_MAX_RETRIES=0")
	tp := topic("redelivery")
	var attempts atomic.Int32
	done := make(chan int32, 1)
	messaging.HandleJSON(bus, "flaky", tp, func(context.Context, event) error {
		if n := attempts.Add(1); n < 2 {
			return errors.New("not yet")
		}
		done <- attempts.Load()
		return nil
	})
	tegeltest.Start(t, app)
	if err := bus.PublishJSON(context.Background(), tp, event{N: 1}); err != nil {
		t.Fatal(err)
	}
	if n := wait(t, done); n != 2 {
		t.Fatalf("attempts %d", n)
	}
}

// poisoned checks that a message that keeps failing moves to the poison
// topic after max_deliveries, and doesn't hold up the messages behind it.
func poisoned(t *testing.T, newBus NewBus) {
	poison := topic("poison")
	app, bus := newBus(t, "TEGEL_MESSAGING_RETRY_MAX_RETRIES=0", "TEGEL_MESSAGING_MAX_DELIVERIES=3", "TEGEL_MESSAGING_POISON_TOPIC="+poison)
	tp := topic("failing")
	var attempts atomic.Int32
	next := make(chan event, 1)
	messaging.HandleJSON(bus, "broken", tp, func(_ context.Context, e event) error {
		if e.N == 1 {
			attempts.Add(1)
			return errors.New("always fails")
		}
		next <- e
		return nil
	})
	got := make(chan *message.Message, 1)
	bus.Handle("poison-watcher", poison, func(m *message.Message) error {
		got <- m
		return nil
	})
	tegeltest.Start(t, app)
	for n := range 2 {
		if err := bus.PublishJSON(context.Background(), tp, event{N: n + 1}); err != nil {
			t.Fatal(err)
		}
	}
	m := wait(t, got)
	if string(m.Payload) != `{"n":1}` || !strings.Contains(m.Metadata.Get("reason_poisoned"), "3 deliveries") {
		t.Fatalf("poisoned %s %v", m.Payload, m.Metadata)
	}
	if wait(t, next).N != 2 {
		t.Fatal("wrong message after the poisoned one")
	}
	if n := attempts.Load(); n != 3 {
		t.Fatalf("attempts %d, want 3", n)
	}
}
