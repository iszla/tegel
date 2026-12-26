package messaging_test

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ThreeDotsLabs/watermill/message"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/messaging"
	"github.com/iszla/tegel/modules/messaging/messagingtest"
	"github.com/iszla/tegel/tegeltest"
)

type order struct {
	ID    string `json:"id"`
	Total int    `json:"total"`
}

var fastRetry = []string{
	"TEGEL_MESSAGING_RETRY_MAX_RETRIES=2",
	"TEGEL_MESSAGING_RETRY_INITIAL_INTERVAL=1ms",
	"TEGEL_MESSAGING_RETRY_MAX_INTERVAL=2ms",
}

func TestInMemoryConformance(t *testing.T) {
	messagingtest.Run(t, func(t *testing.T, env ...string) (*core.App, *messaging.Bus) {
		app := tegeltest.New(t, tegeltest.WithEnv(env...))
		return app, messaging.New(app, messaging.NewInMemory())
	})
}

func newBus(t *testing.T, env ...string) (*messaging.Bus, func()) {
	t.Helper()
	app := tegeltest.New(t, tegeltest.WithEnv(env...))
	bus := messaging.New(app, messaging.NewInMemory())
	return bus, func() { tegeltest.Start(t, app) }
}

func wait[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out")
	}
	var zero T
	return zero
}

func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal("condition not met in time")
}

func TestRetriesThenSucceeds(t *testing.T) {
	bus, start := newBus(t, fastRetry...)
	var attempts atomic.Int32
	done := make(chan order, 1)
	messaging.HandleJSON(bus, "flaky", "orders", func(ctx context.Context, o order) error {
		// Each attempt gets a live context, not the previous one's.
		if err := ctx.Err(); err != nil {
			return messaging.Permanent(err)
		}
		if attempts.Add(1) < 3 {
			return errors.New("try again")
		}
		done <- o
		return nil
	})
	start()
	if err := bus.PublishJSON(context.Background(), "orders", order{ID: "o-1"}); err != nil {
		t.Fatal(err)
	}
	if o := wait(t, done); o.ID != "o-1" || attempts.Load() != 3 {
		t.Fatalf("order %+v after %d attempts", o, attempts.Load())
	}
}

func TestExhaustedRetriesAndPanicsGoToPoisonTopic(t *testing.T) {
	bus, start := newBus(t, append(fastRetry, "TEGEL_MESSAGING_POISON_TOPIC=poison", "TEGEL_MESSAGING_MAX_DELIVERIES=2")...)
	var attempts atomic.Int32
	messaging.HandleJSON(bus, "broken", "orders", func(_ context.Context, o order) error {
		attempts.Add(1)
		if o.ID == "panic" {
			panic("boom")
		}
		return errors.New("always fails")
	})
	poisoned := make(chan *message.Message, 2)
	bus.Handle("poison-watcher", "poison", func(m *message.Message) error {
		poisoned <- m
		return nil
	})
	start()
	for _, id := range []string{"fail", "panic"} {
		if err := bus.PublishJSON(context.Background(), "orders", order{ID: id}); err != nil {
			t.Fatal(err)
		}
		m := wait(t, poisoned)
		if !strings.Contains(string(m.Payload), id) || m.Metadata.Get("reason_poisoned") == "" {
			t.Fatalf("poisoned %s %v", m.Payload, m.Metadata)
		}
	}
	if n := attempts.Load(); n != 12 {
		t.Fatalf("attempts %d, want 3 per delivery and 2 deliveries per message", n)
	}
}

func TestPermanentErrorsAndBadJSONAreNotRetried(t *testing.T) {
	bus, start := newBus(t, append(fastRetry, "TEGEL_MESSAGING_POISON_TOPIC=poison")...)
	var attempts atomic.Int32
	messaging.HandleJSON(bus, "strict", "orders", func(context.Context, order) error {
		attempts.Add(1)
		return messaging.Permanent(errors.New("order total must be positive"))
	})
	poisoned := make(chan *message.Message, 2)
	bus.Handle("poison-watcher", "poison", func(m *message.Message) error {
		poisoned <- m
		return nil
	})
	start()
	_ = bus.PublishJSON(context.Background(), "orders", order{ID: "x"})
	wait(t, poisoned)
	_ = bus.Publish(context.Background(), "orders", message.NewMessage("raw-1", []byte("{not json")))
	if m := wait(t, poisoned); m.UUID != "raw-1" {
		t.Fatalf("poisoned %s", m.UUID)
	}
	if attempts.Load() != 1 {
		t.Fatalf("attempts %d", attempts.Load())
	}
}

// Zero-config, a message that keeps failing must not be redelivered
// forever: it would hot-loop on NATS and, on the SQL broker, block every
// later message on its topic.
func TestMessageThatKeepsFailingGoesToTheDefaultPoisonTopic(t *testing.T) {
	bus, start := newBus(t, fastRetry...)
	var attempts atomic.Int32
	next := make(chan struct{}, 1)
	messaging.HandleJSON(bus, "broken", "orders", func(_ context.Context, o order) error {
		if o.ID == "good" {
			next <- struct{}{}
			return nil
		}
		attempts.Add(1)
		panic("nil field")
	})
	poisoned := make(chan *message.Message, 1)
	bus.Handle("poison-watcher", "tegel_messaging_poison", func(m *message.Message) error {
		poisoned <- m
		return nil
	})
	start()
	_ = bus.PublishJSON(context.Background(), "orders", order{ID: "bad"})
	_ = bus.PublishJSON(context.Background(), "orders", order{ID: "good"})
	m := wait(t, poisoned)
	if !strings.Contains(string(m.Payload), "bad") || !strings.Contains(m.Metadata.Get("reason_poisoned"), "5 deliveries") {
		t.Fatalf("poisoned %s %v", m.Payload, m.Metadata)
	}
	wait(t, next)
	if n := attempts.Load(); n != 15 {
		t.Fatalf("attempts %d, want 3 per delivery and 5 deliveries", n)
	}
}

func TestPermanentErrorWithoutPoisonTopicGoesToTheDefaultOne(t *testing.T) {
	bus, start := newBus(t, fastRetry...)
	var attempts atomic.Int32
	next := make(chan struct{}, 1)
	messaging.HandleJSON(bus, "strict", "orders", func(_ context.Context, o order) error {
		attempts.Add(1)
		if o.ID == "bad" {
			return messaging.Permanent(errors.New("invalid"))
		}
		next <- struct{}{}
		return nil
	})
	poisoned := make(chan *message.Message, 1)
	bus.Handle("poison-watcher", "tegel_messaging_poison", func(m *message.Message) error {
		poisoned <- m
		return nil
	})
	start()
	_ = bus.PublishJSON(context.Background(), "orders", order{ID: "bad"})
	_ = bus.PublishJSON(context.Background(), "orders", order{ID: "good"})
	wait(t, poisoned)
	wait(t, next)
	eventually(t, func() bool { return attempts.Load() == 2 })
}

// countingBroker stamps each delivery with a count, as brokers that track
// deliveries themselves (NATS, SQS) do.
type countingBroker struct {
	*messaging.InMemory
	count string
}

type countingSubscriber struct {
	message.Subscriber
	count string
}

func (b countingBroker) Subscriber(group string) (message.Subscriber, error) {
	sub, err := b.InMemory.Subscriber(group)
	return countingSubscriber{sub, b.count}, err
}

func (s countingSubscriber) Subscribe(ctx context.Context, topic string) (<-chan *message.Message, error) {
	in, err := s.Subscriber.Subscribe(ctx, topic)
	if err != nil {
		return nil, err
	}
	out := make(chan *message.Message)
	go func() {
		defer close(out)
		for m := range in {
			m.Metadata.Set(messaging.DeliveriesKey, s.count)
			out <- m
		}
	}()
	return out, nil
}

// A broker's own delivery count wins over the bus's in-process one, which
// starts at zero on every replica and after every restart.
func TestBrokersDeliveryCountDecidesWhenToGiveUp(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv(append(fastRetry, "TEGEL_MESSAGING_MAX_DELIVERIES=3")...))
	bus := messaging.New(app, countingBroker{messaging.NewInMemory(), "3"})
	var attempts atomic.Int32
	var leaked atomic.Bool
	bus.Handle("broken", "orders", func(m *message.Message) error {
		attempts.Add(1)
		leaked.Store(m.Metadata.Get(messaging.DeliveriesKey) != "")
		return errors.New("always fails")
	})
	poisoned := make(chan *message.Message, 1)
	bus.Handle("poison-watcher", "tegel_messaging_poison", func(m *message.Message) error {
		poisoned <- m
		return nil
	})
	tegeltest.Start(t, app)
	_ = bus.Publish(context.Background(), "orders", messaging.NewMessage([]byte("{}")))
	m := wait(t, poisoned)
	if n := attempts.Load(); n != 3 {
		t.Fatalf("attempts %d, want one delivery with 2 retries", n)
	}
	if leaked.Load() || m.Metadata.Get(messaging.DeliveriesKey) != "" {
		t.Fatal("the delivery count leaked into the handler or the poisoned message")
	}
}

func TestTraceContextFlowsFromPublisherToHandler(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	prevTP, prevProp := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTracerProvider(prevTP); otel.SetTextMapPropagator(prevProp) })

	bus, start := newBus(t)
	got := make(chan trace.SpanContext, 1)
	messaging.HandleJSON(bus, "traced", "orders", func(ctx context.Context, _ order) error {
		got <- trace.SpanContextFromContext(ctx)
		return nil
	})
	start()
	ctx, span := tp.Tracer("test").Start(context.Background(), "http request")
	if err := bus.PublishJSON(ctx, "orders", order{ID: "o"}); err != nil {
		t.Fatal(err)
	}
	span.End()
	if sc := wait(t, got); sc.TraceID() != span.SpanContext().TraceID() {
		t.Fatalf("trace %s, want %s", sc.TraceID(), span.SpanContext().TraceID())
	}
	eventually(t, func() bool {
		kinds := map[trace.SpanKind]bool{}
		for _, s := range exp.GetSpans() {
			kinds[s.SpanKind] = true
		}
		return kinds[trace.SpanKindProducer] && kinds[trace.SpanKindConsumer]
	})
}

func TestPublishBeforeStartFails(t *testing.T) {
	bus, _ := newBus(t)
	if err := bus.PublishJSON(context.Background(), "orders", order{}); err == nil || !strings.Contains(err.Error(), "before the app started") {
		t.Fatalf("err %v", err)
	}
}

func TestHandlersAfterStartPanic(t *testing.T) {
	bus, start := newBus(t)
	start()
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic")
		}
	}()
	bus.Handle("late", "x", func(*message.Message) error { return nil })
}

func TestDuplicateHandlerNamesAreAnError(t *testing.T) {
	app := tegeltest.New(t)
	bus := messaging.New(app, messaging.NewInMemory())
	bus.Handle("h", "a", func(*message.Message) error { return nil })
	bus.Handle("h", "b", func(*message.Message) error { return nil })
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), `"h"`) {
		t.Fatalf("err %v", err)
	}
}

func TestInvalidConfig(t *testing.T) {
	for env, want := range map[string]string{
		"TEGEL_MESSAGING_RETRY_MAX_RETRIES=-1": "max_retries",
		"TEGEL_MESSAGING_MAX_DELIVERIES=0":     "max_deliveries",
		"TEGEL_MESSAGING_POISON_TOPIC=":        "poison_topic",
	} {
		app := tegeltest.New(t, tegeltest.WithEnv(env))
		messaging.New(app, messaging.NewInMemory())
		if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v", env, err)
		}
	}
}

func TestReadinessReportsRouter(t *testing.T) {
	app := tegeltest.New(t)
	bus := messaging.New(app, messaging.NewInMemory())
	bus.Handle("h", "a", func(*message.Message) error { return nil })
	srv := tegeltest.Start(t, app)
	if res := srv.GetManagement("/health/ready"); res.Status != 200 || !strings.Contains(res.Body, "messaging") {
		t.Fatalf("%+v", res)
	}
}

// CLI commands that start hooks (migrate, users, jobs run) can publish,
// but only `serve` consumes: a short-lived process must not handle
// messages, least of all against a schema migrate hasn't updated yet.
func TestStopWaitsForTheRouter(t *testing.T) {
	// On one processor the router only gets on when stop waits for it.
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	var log bytes.Buffer
	t.Run("app", func(t *testing.T) {
		app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithStdout(&log), core.WithStderr(&log)))
		bus := messaging.New(app, messaging.NewInMemory())
		bus.Handle("h", "orders", func(*message.Message) error { return nil })
		tegeltest.Start(t, app)
	})
	router, app := strings.Index(log.String(), "All messages processed"), strings.Index(log.String(), "msg=stopped")
	if router < 0 || app < 0 || router > app {
		t.Fatalf("the router should finish before the app has stopped:\n%s", log.String())
	}
}

func TestHandlersRunOnlyWhenServing(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"oneoff"})))
	bus := messaging.New(app, messaging.NewInMemory())
	handled := make(chan struct{}, 1)
	bus.Handle("h", "t", func(*message.Message) error { handled <- struct{}{}; return nil })
	app.Command(core.Command{Name: "oneoff", WithHooks: true, Run: func(ctx context.Context, _ []string) error {
		if err := bus.Publish(ctx, "t", messaging.NewMessage([]byte("x"))); err != nil {
			return err
		}
		select {
		case <-handled:
			return errors.New("handler consumed a message during a CLI command")
		case <-time.After(200 * time.Millisecond):
			return nil
		}
	}})
	if err := app.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
}

type recordingPublisher struct{ got []*message.Message }

func (r *recordingPublisher) Publish(_ string, msgs ...*message.Message) error {
	r.got = append(r.got, msgs...)
	return nil
}

func (r *recordingPublisher) Close() error { return nil }

func TestPublishWithAddsMetadataAndWorksBeforeStart(t *testing.T) {
	bus, _ := newBus(t)
	rec := &recordingPublisher{}
	if err := bus.PublishWith(context.Background(), rec, "orders", messaging.NewMessage([]byte("{}"))); err != nil {
		t.Fatal(err)
	}
	if _, ok := bus.Broker().(*messaging.InMemory); !ok {
		t.Fatal("Broker")
	}
	if len(rec.got) != 1 || rec.got[0].Metadata.Get("correlation_id") == "" {
		t.Fatalf("got %+v", rec.got)
	}
}

type failingBroker struct{ *messaging.InMemory }

type failingSubscriber struct{ message.Subscriber }

func (failingSubscriber) Subscribe(context.Context, string) (<-chan *message.Message, error) {
	return nil, errors.New("topic not found")
}

func (f failingBroker) Subscriber(string) (message.Subscriber, error) {
	return failingSubscriber{}, nil
}

func TestSubscribeFailureFailsStartInsteadOfHanging(t *testing.T) {
	app := tegeltest.New(t)
	bus := messaging.New(app, failingBroker{messaging.NewInMemory()})
	bus.Handle("h", "a", func(*message.Message) error { return nil })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := app.Start(ctx)
	if err == nil || !strings.Contains(err.Error(), "topic not found") {
		t.Fatalf("err %v", err)
	}
}

// redelivering is an in-memory broker that redelivers after a deadline.
type redelivering struct {
	messaging.Broker
	after time.Duration
}

func (r redelivering) RedeliverAfter() time.Duration { return r.after }

// Retries that can outlast the broker's redelivery would handle a message
// twice at once, so that config is refused.
func TestRetriesMustFitTheBrokersRedelivery(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_MESSAGING_HANDLER_TIMEOUT=30s"))
	messaging.New(app, redelivering{messaging.NewInMemory(), 30 * time.Second})
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "redeliver") {
		t.Fatalf("err %v", err)
	}
	ok := tegeltest.New(t, tegeltest.WithEnv("TEGEL_MESSAGING_HANDLER_TIMEOUT=5s"))
	messaging.New(ok, redelivering{messaging.NewInMemory(), 30 * time.Second})
	tegeltest.Start(t, ok)
}

// ctxCheckingBroker refuses to publish with a cancelled context, as
// database-backed publishers (messaging/sql) do.
type ctxCheckingBroker struct{ *messaging.InMemory }

type ctxCheckingPublisher struct{ message.Publisher }

func (b ctxCheckingBroker) Publisher() (message.Publisher, error) {
	pub, err := b.InMemory.Publisher()
	return ctxCheckingPublisher{pub}, err
}

func (p ctxCheckingPublisher) Publish(topic string, msgs ...*message.Message) error {
	for _, m := range msgs {
		if err := m.Context().Err(); err != nil {
			return err
		}
	}
	return p.Publisher.Publish(topic, msgs...)
}

// The handler timeout's context ends with the handler; moving the message
// to the poison topic afterwards must not use it.
func TestPoisonTopicPublishesWithALiveContext(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv(append(fastRetry, "TEGEL_MESSAGING_MAX_DELIVERIES=1", "TEGEL_MESSAGING_HANDLER_TIMEOUT=10s")...))
	bus := messaging.New(app, ctxCheckingBroker{messaging.NewInMemory()})
	bus.Handle("broken", "orders", func(*message.Message) error { return errors.New("always fails") })
	poisoned := make(chan *message.Message, 1)
	bus.Handle("poison-watcher", "tegel_messaging_poison", func(m *message.Message) error {
		poisoned <- m
		return nil
	})
	tegeltest.Start(t, app)
	if err := bus.Publish(context.Background(), "orders", messaging.NewMessage([]byte("{}"))); err != nil {
		t.Fatal(err)
	}
	wait(t, poisoned)
}
