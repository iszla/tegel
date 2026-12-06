//go:build integration

package nats_test

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ThreeDotsLabs/watermill"
	"github.com/ThreeDotsLabs/watermill/message"
	natsgo "github.com/nats-io/nats.go"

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

func natsTopic(name string) string { return "tegel_" + name + "_" + strings.ToLower(rand.Text()[:10]) }

func rawJS(t *testing.T, url string) (*natsgo.Conn, natsgo.JetStreamContext) {
	t.Helper()
	nc, err := natsgo.Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	js, err := nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	return nc, js
}

func startBus(t *testing.T, url string, handlers map[string]chan string, tp string) (*core.App, *messaging.Bus) {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_NATS_URL="+url))
	bus := messaging.New(app, nats.New(app))
	for group, ch := range handlers {
		bus.Handle(group, tp, func(m *message.Message) error { ch <- string(m.Payload); return nil })
	}
	tegeltest.Start(t, app)
	return app, bus
}

func publish(t *testing.T, bus *messaging.Bus, tp, payload string) {
	t.Helper()
	if err := bus.Publish(context.Background(), tp, message.NewMessage(watermill.NewUUID(), []byte(payload))); err != nil {
		t.Fatal(err)
	}
}

func next(t *testing.T, ch chan string) string {
	t.Helper()
	select {
	case s := <-ch:
		return s
	case <-time.After(30 * time.Second):
		t.Fatal("timed out")
	}
	return ""
}

// A handler added later must not replay the topic's history.
func TestNewGroupsStartAtNewMessages(t *testing.T) {
	url := containers.NATS(t)
	tp := natsTopic("history")
	old := make(chan string, 10)
	app, bus := startBus(t, url, map[string]chan string{"old": old}, tp)
	publish(t, bus, tp, "a")
	if got := next(t, old); got != "a" {
		t.Fatalf("old got %q", got)
	}
	_ = app.Stop(context.Background())

	added := make(chan string, 10)
	_, bus = startBus(t, url, map[string]chan string{"old": old, "added": added}, tp)
	publish(t, bus, tp, "b")
	if got := next(t, added); got != "b" {
		t.Fatalf("new group replayed history: got %q first", got)
	}
	if got := next(t, old); got != "b" {
		t.Fatalf("old group got %q", got)
	}
}

// Consumers created before deliver-new keep working.
func TestExistingConsumersStillSubscribe(t *testing.T) {
	url := containers.NATS(t)
	tp := natsTopic("legacy")
	nc, js := rawJS(t, url)
	if _, err := js.AddStream(&natsgo.StreamConfig{Name: nats.StreamName("", tp), Subjects: []string{tp}}); err != nil {
		t.Fatal(err)
	}
	durable := nats.StreamName("", "legacy_"+tp)
	if _, err := js.QueueSubscribe(tp, durable, func(*natsgo.Msg) {}, natsgo.Durable(durable), natsgo.DeliverAll(), natsgo.AckExplicit(), natsgo.AckWait(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	nc.Close() // leaves the durable consumer behind, like an app from before

	got := make(chan string, 10)
	_, bus := startBus(t, url, map[string]chan string{"legacy": got}, tp)
	publish(t, bus, tp, "c")
	if s := next(t, got); s != "c" {
		t.Fatalf("got %q", s)
	}
}

// Streams keep messages for max_age (7 days by default), also streams
// created before the limit existed.
func TestStreamsHaveAMaxAge(t *testing.T) {
	url := containers.NATS(t)
	tp := natsTopic("retention")
	_, js := rawJS(t, url)
	name := nats.StreamName("", tp)
	if _, err := js.AddStream(&natsgo.StreamConfig{Name: name, Subjects: []string{tp}}); err != nil {
		t.Fatal(err)
	}
	_, bus := startBus(t, url, nil, tp)
	publish(t, bus, tp, "d")
	info, err := js.StreamInfo(name)
	if err != nil || info.Config.MaxAge != 7*24*time.Hour {
		t.Fatalf("max age %v %v", info.Config.MaxAge, err)
	}
}

// Consumers get ack_wait on the server, not just in the client, also
// consumers created before with the server's 30s default. Otherwise the
// server redelivers after 30s, while messaging.New checks its retry budget
// against ack_wait.
func TestConsumersUseTheConfiguredAckWait(t *testing.T) {
	url := containers.NATS(t)
	tp := natsTopic("ackwait")
	nc, js := rawJS(t, url)
	stream := nats.StreamName("", tp)
	if _, err := js.AddStream(&natsgo.StreamConfig{Name: stream, Subjects: []string{tp}}); err != nil {
		t.Fatal(err)
	}
	durable := nats.StreamName("", "nats.test_old_"+tp) // messaging prefixes groups with the app name
	if _, err := js.QueueSubscribe(tp, durable, func(*natsgo.Msg) {}, natsgo.Durable(durable), natsgo.DeliverAll(), natsgo.AckExplicit()); err != nil {
		t.Fatal(err)
	}
	nc.Close() // leaves a consumer with the server's default ack wait behind

	_, js = rawJS(t, url)
	old, fresh := make(chan string, 10), make(chan string, 10)
	_, bus := startBus(t, url, map[string]chan string{"old": old, "fresh": fresh}, tp)
	n := 0
	for ci := range js.Consumers(stream) {
		n++
		if ci.Config.AckWait != 3*time.Minute {
			t.Errorf("consumer %s: ack_wait %s, want 3m", ci.Name, ci.Config.AckWait)
		}
	}
	if n != 2 {
		t.Fatalf("%d consumers", n)
	}
	publish(t, bus, tp, "e")
	if s := next(t, old); s != "e" {
		t.Fatalf("old got %q", s)
	}
	if s := next(t, fresh); s != "e" {
		t.Fatalf("fresh got %q", s)
	}
}

// failing starts an app whose handler on tp always fails, once per
// delivery, and reports each delivery's time on deliveries.
func failing(t *testing.T, url, tp string, env ...string) (*core.App, chan time.Time) {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(append(env, "TEGEL_NATS_URL="+url, "TEGEL_MESSAGING_RETRY_MAX_RETRIES=0",
		"TEGEL_MESSAGING_POISON_TOPIC="+tp+"_poison")...))
	bus := messaging.New(app, nats.New(app))
	deliveries := make(chan time.Time, 10)
	bus.Handle("broken", tp, func(*message.Message) error {
		deliveries <- time.Now()
		return errors.New("always fails")
	})
	tegeltest.Start(t, app)
	publish(t, bus, tp, "f")
	return app, deliveries
}

func nextTime(t *testing.T, ch chan time.Time) time.Time {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(30 * time.Second):
		t.Fatal("timed out")
	}
	return time.Time{}
}

// A nacked message comes back after nak_delay, not at once: otherwise a
// message that keeps failing spins in a tight loop.
func TestNackedMessagesComeBackAfterADelay(t *testing.T) {
	url := containers.NATS(t)
	_, deliveries := failing(t, url, natsTopic("nakdelay"), "TEGEL_NATS_NAK_DELAY=500ms")
	first := nextTime(t, deliveries)
	if gap := nextTime(t, deliveries).Sub(first); gap < 450*time.Millisecond {
		t.Fatalf("redelivered after %v, want at least nak_delay", gap)
	}
}

// The server counts deliveries, so the poison decision survives a restart
// (and replicas sharing the work), where an in-process count starts over.
func TestDeliveryCountSurvivesARestart(t *testing.T) {
	url := containers.NATS(t)
	tp := natsTopic("restart")
	env := []string{"TEGEL_MESSAGING_MAX_DELIVERIES=2", "TEGEL_NATS_NAK_DELAY=100ms"}
	app, deliveries := failing(t, url, tp, env...)
	nextTime(t, deliveries)
	time.Sleep(50 * time.Millisecond) // let the nak reach the server
	_ = app.Stop(context.Background())

	app = tegeltest.New(t, tegeltest.WithEnv(append(env, "TEGEL_NATS_URL="+url, "TEGEL_MESSAGING_RETRY_MAX_RETRIES=0",
		"TEGEL_MESSAGING_POISON_TOPIC="+tp+"_poison")...))
	bus := messaging.New(app, nats.New(app))
	var attempts atomic.Int32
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
	if got := next(t, poisoned); got != "f" {
		t.Fatalf("poisoned %q", got)
	}
	if n := attempts.Load(); n != 1 {
		t.Fatalf("%d deliveries after the restart, want 1 (the second of 2)", n)
	}
}

// Durable consumers outlive the app: stopping it must not delete them, or
// messages published during a deploy are lost.
func TestRestartedAppGetsMessagesPublishedWhileDown(t *testing.T) {
	url := containers.NATS(t)
	tp := natsTopic("down")
	got := make(chan string, 10)
	app, _ := startBus(t, url, map[string]chan string{"durable": got}, tp)
	_ = app.Stop(context.Background())

	other, bus := startBus(t, url, nil, tp)
	publish(t, bus, tp, "while-down")
	_ = other.Stop(context.Background())

	startBus(t, url, map[string]chan string{"durable": got}, tp)
	if s := next(t, got); s != "while-down" {
		t.Fatalf("got %q", s)
	}
}
