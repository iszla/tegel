//go:build integration

package nats_test

import (
	"context"
	"crypto/rand"
	"strings"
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
