// Package messaging publishes and consumes messages through Watermill, with
// retries, a poison topic, trace propagation and lifecycle handled by the
// app. Backends (nats, sql, gcp, aws, or NewInMemory) provide the Broker.
package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/ThreeDotsLabs/watermill"
	"github.com/ThreeDotsLabs/watermill/message"
	"github.com/ThreeDotsLabs/watermill/message/router/middleware"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/health"
	"github.com/iszla/tegel/core/requestid"
)

const scope = "github.com/iszla/tegel/modules/messaging"

// Broker is a messaging backend. Its publisher and subscribers are usable
// once the app has started the backend (backends are constructed before the
// Bus, so they start first).
type Broker interface {
	// Publisher returns the shared publisher.
	Publisher() (message.Publisher, error)
	// Subscriber returns a subscriber for a consumer group: every group
	// receives every message on a topic, and replicas sharing a group split
	// the messages between them.
	Subscriber(group string) (message.Subscriber, error)
}

// DeliveriesKey is the metadata key a backend sets on a received message
// to how often the broker has delivered it, counting this delivery, when
// the broker tracks that (NATS, SQS). The bus reads and removes it before
// the handler runs; without it, the bus counts deliveries in the process.
const DeliveriesKey = "tegel_deliveries"

// Config is the messaging config section.
type Config struct {
	Retry RetryConfig `config:"retry"`
	// MaxDeliveries is how often the broker may deliver a message that
	// keeps failing (each delivery with its retries) before it moves to
	// PoisonTopic.
	MaxDeliveries  int           `config:"max_deliveries"`
	PoisonTopic    string        `config:"poison_topic"`
	HandlerTimeout time.Duration `config:"handler_timeout"`
	CloseTimeout   time.Duration `config:"close_timeout"`
}

// RetryConfig controls in-process retries before a message is nacked or
// sent to the poison topic.
type RetryConfig struct {
	MaxRetries      int           `config:"max_retries"`
	InitialInterval time.Duration `config:"initial_interval"`
	MaxInterval     time.Duration `config:"max_interval"`
	Multiplier      float64       `config:"multiplier"`
}

// DefaultConfig returns the defaults.
func DefaultConfig() Config {
	return Config{
		Retry:          RetryConfig{MaxRetries: 3, InitialInterval: 100 * time.Millisecond, MaxInterval: 10 * time.Second, Multiplier: 2},
		MaxDeliveries:  5,
		PoisonTopic:    "tegel_messaging_poison",
		HandlerTimeout: 30 * time.Second,
		CloseTimeout:   30 * time.Second,
	}
}

// Validate checks the config.
func (c Config) Validate() error {
	var errs []error
	if c.Retry.MaxRetries < 0 {
		errs = append(errs, errors.New("retry.max_retries must not be negative"))
	}
	if c.Retry.InitialInterval < 0 || c.Retry.MaxInterval < c.Retry.InitialInterval {
		errs = append(errs, errors.New("retry intervals must satisfy 0 <= initial_interval <= max_interval"))
	}
	if c.MaxDeliveries < 1 {
		errs = append(errs, errors.New("max_deliveries must be at least 1"))
	}
	if c.PoisonTopic == "" {
		errs = append(errs, errors.New("poison_topic must not be empty"))
	}
	if c.Retry.Multiplier < 1 {
		errs = append(errs, errors.New("retry.multiplier must be at least 1"))
	}
	if c.HandlerTimeout < 0 || c.CloseTimeout <= 0 {
		errs = append(errs, errors.New("handler_timeout must not be negative and close_timeout must be positive"))
	}
	return errors.Join(errs...)
}

type permanent struct{ err error }

func (p permanent) Error() string { return p.err.Error() }
func (p permanent) Unwrap() error { return p.err }

// Permanent marks err as not worth retrying (invalid input, for example).
// The message goes straight to the poison topic.
func Permanent(err error) error { return permanent{err} }

// IsPermanent reports whether err was marked with Permanent.
func IsPermanent(err error) bool { return errors.As(err, new(permanent)) }

// exhausted is the error of a message's last allowed delivery.
type exhausted struct {
	err        error
	deliveries int
}

func (e exhausted) Error() string {
	return fmt.Sprintf("gave up after %d deliveries: %v", e.deliveries, e.err)
}
func (e exhausted) Unwrap() error { return e.err }

// maxTracked bounds the in-process delivery counts. A count is dropped
// when its message is handled or poisoned; one whose redelivery went to
// another replica lingers until the map is reset at this size.
const maxTracked = 10_000

type handler struct {
	name, topic string
	fn          message.NoPublishHandlerFunc
}

// Bus publishes messages and runs the handlers.
type Bus struct {
	app    *core.App
	broker Broker
	cfg    Config
	log    *slog.Logger
	wlog   watermill.LoggerAdapter

	mu       sync.Mutex
	handlers []handler

	// deliveries counts deliveries per handler and message, for brokers
	// that don't count them (see DeliveriesKey).
	countMu    sync.Mutex
	deliveries map[string]int
	started    bool
	pub        message.Publisher
	router     *message.Router
	done       chan struct{} // closed when the router has returned
}

// New creates the bus on broker. Register handlers before the app starts.
func New(app *core.App, broker Broker) *Bus {
	log := app.Logger("messaging")
	b := &Bus{app: app, broker: broker, cfg: DefaultConfig(), log: log, wlog: watermill.NewSlogLogger(log), deliveries: map[string]int{}}
	if err := app.Bind("messaging", &b.cfg); err != nil {
		return b
	}
	if r, ok := broker.(Redeliverer); ok {
		if after, took := r.RedeliverAfter(), b.cfg.handlingTime(); after > 0 && (took == 0 || took >= after) {
			app.AddError(fmt.Errorf("messaging: a message can spend %v in its handler with retries (handler_timeout %v, unbounded if 0), "+
				"but the broker redelivers it after %v and it would be handled twice: raise the broker's deadline or lower retry or handler_timeout",
				took, b.cfg.HandlerTimeout, after))
		}
	}
	app.Hook(core.Hook{Name: "messaging", Start: b.start, Stop: b.stop})
	app.Health().Add(health.Check{Name: "messaging", Func: func(context.Context) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.router != nil && !b.router.IsRunning() {
			return errors.New("router is not running")
		}
		return nil
	}})
	return b
}

// Redeliverer is a Broker that hands an unacknowledged message to another
// consumer after a deadline (an ack wait or visibility timeout). The bus
// refuses retry settings that could outlast it.
type Redeliverer interface {
	RedeliverAfter() time.Duration
}

// handlingTime is the longest a message can spend in the handler with its
// retries: every attempt up to the timeout, plus the backoff between them.
// Zero means unbounded (no handler timeout).
func (c Config) handlingTime() time.Duration {
	if c.HandlerTimeout <= 0 {
		return 0
	}
	total := time.Duration(c.Retry.MaxRetries+1) * c.HandlerTimeout
	wait := c.Retry.InitialInterval
	for range c.Retry.MaxRetries {
		total += wait
		wait = min(time.Duration(float64(wait)*max(c.Retry.Multiplier, 1)), c.Retry.MaxInterval)
	}
	return total
}

// Broker returns the backend the bus runs on.
func (b *Bus) Broker() Broker { return b.broker }

// Handle registers fn for messages on topic. name identifies the handler
// in logs and traces and is its consumer group, so keep it stable.
func (b *Bus) Handle(name, topic string, fn func(*message.Message) error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.started {
		panic("messaging: handler " + name + " registered after the app started")
	}
	for _, h := range b.handlers {
		if h.name == name {
			b.app.AddError(fmt.Errorf("messaging: two handlers are named %q", name))
		}
	}
	b.handlers = append(b.handlers, handler{name: name, topic: topic, fn: fn})
}

// HandleJSON registers fn for JSON messages on topic. A payload that isn't
// valid JSON for T is a permanent error.
func HandleJSON[T any](b *Bus, name, topic string, fn func(ctx context.Context, v T) error) {
	b.Handle(name, topic, func(m *message.Message) error {
		var v T
		if err := json.Unmarshal(m.Payload, &v); err != nil {
			return Permanent(fmt.Errorf("decoding %s message: %w", topic, err))
		}
		return fn(m.Context(), v)
	})
}

// Publish sends messages to topic. ctx's trace and request ID travel along
// in the metadata.
func (b *Bus) Publish(ctx context.Context, topic string, msgs ...*message.Message) error {
	b.mu.Lock()
	pub := b.pub
	b.mu.Unlock()
	if pub == nil {
		return errors.New("messaging: publish before the app started")
	}
	return b.PublishWith(ctx, pub, topic, msgs...)
}

// PublishWith sends messages through pub instead of the broker, with the
// same trace and correlation metadata as Publish. messaging/sql's outbox
// uses it to publish inside a database transaction.
func (b *Bus) PublishWith(ctx context.Context, pub message.Publisher, topic string, msgs ...*message.Message) error {
	ctx, span := otel.Tracer(scope).Start(ctx, "publish "+topic, trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(attribute.String("messaging.destination.name", topic), attribute.Int("messaging.batch.message_count", len(msgs))))
	defer span.End()
	for _, m := range msgs {
		otel.GetTextMapPropagator().Inject(ctx, metadataCarrier(m.Metadata))
		if middleware.MessageCorrelationID(m) == "" {
			id := requestid.From(ctx)
			if id == "" {
				id = watermill.NewUUID()
			}
			middleware.SetCorrelationID(id, m)
		}
	}
	if err := pub.Publish(topic, msgs...); err != nil {
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("messaging: publishing to %s: %w", topic, err)
	}
	return nil
}

// PublishJSON publishes v as a JSON message with a new UUID.
func (b *Bus) PublishJSON(ctx context.Context, topic string, v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("messaging: encoding %s message: %w", topic, err)
	}
	return b.Publish(ctx, topic, message.NewMessage(watermill.NewUUID(), payload))
}

// NewMessage returns a message with a new UUID, for Publish.
func NewMessage(payload []byte) *message.Message {
	return message.NewMessage(watermill.NewUUID(), payload)
}

func (b *Bus) start(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.started = true
	pub, err := b.broker.Publisher()
	if err != nil {
		return fmt.Errorf("messaging publisher: %w", err)
	}
	b.pub = pub
	// Only serving consumes. CLI commands that start hooks (migrate,
	// users, jobs run) can publish but are too short-lived to handle
	// messages, and migrate runs them before the schema is up to date.
	if len(b.handlers) == 0 || b.app.CommandName() != "serve" {
		return nil
	}

	router, err := message.NewRouter(message.RouterConfig{CloseTimeout: b.cfg.CloseTimeout}, b.wlog)
	if err != nil {
		return err
	}
	router.AddMiddleware(b.trace, middleware.CorrelationID)
	poison, err := middleware.PoisonQueueWithFilter(pub, b.cfg.PoisonTopic, func(err error) bool {
		return IsPermanent(err) || errors.As(err, new(exhausted))
	})
	if err != nil {
		return err
	}
	router.AddMiddleware(poison, b.countDeliveries)
	router.AddMiddleware(middleware.Retry{
		MaxRetries:      b.cfg.Retry.MaxRetries,
		InitialInterval: b.cfg.Retry.InitialInterval,
		MaxInterval:     b.cfg.Retry.MaxInterval,
		Multiplier:      b.cfg.Retry.Multiplier,
		ShouldRetry:     func(p middleware.RetryParams) bool { return !IsPermanent(p.Err) },
		// The timeout below cancels an attempt's context; each retry needs
		// a fresh one or it fails at once.
		ResetContextOnRetry: true,
		Logger:              b.wlog,
	}.Middleware)
	if b.cfg.HandlerTimeout > 0 {
		router.AddMiddleware(middleware.Timeout(b.cfg.HandlerTimeout))
	}
	router.AddMiddleware(middleware.Recoverer)

	group := b.app.Name()
	for _, h := range b.handlers {
		sub, err := b.broker.Subscriber(group + "_" + h.name)
		if err != nil {
			return fmt.Errorf("messaging subscriber for %s: %w", h.name, err)
		}
		router.AddConsumerHandler(h.name, h.topic, sub, h.fn)
	}
	b.router = router
	runCtx := context.WithoutCancel(ctx)
	failed := make(chan error, 1)
	done := make(chan struct{})
	b.done = done
	go func() {
		defer close(done)
		if err := router.Run(runCtx); err != nil {
			b.log.ErrorContext(runCtx, "messaging router stopped", "err", err)
			failed <- err
		}
	}()
	select {
	case <-router.Running():
		return nil
	case err := <-failed:
		return fmt.Errorf("messaging: starting handlers: %w", err)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// stop returns when the router has, so that nothing of it runs, or logs,
// after the app has stopped.
func (b *Bus) stop(ctx context.Context) error {
	b.mu.Lock()
	router, done := b.router, b.done
	b.mu.Unlock()
	if router == nil {
		return nil
	}
	if err := router.Close(); err != nil {
		return err
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// countDeliveries marks the error of a message's last allowed delivery,
// so the poison middleware moves it to the poison topic instead of the
// broker redelivering it forever.
func (b *Bus) countDeliveries(h message.HandlerFunc) message.HandlerFunc {
	return func(m *message.Message) ([]*message.Message, error) {
		key := message.HandlerNameFromCtx(m.Context()) + "\x00" + m.UUID
		n := b.delivery(m, key)
		// The handler timeout cancels the context it set on m; restore
		// the delivery's own, which the poison topic publishes with.
		ctx := m.Context()
		out, err := h(m)
		m.SetContext(ctx)
		switch {
		case err == nil:
			b.forget(key)
			return out, nil
		case IsPermanent(err):
			b.forget(key)
		case n >= b.cfg.MaxDeliveries:
			b.forget(key)
			err = exhausted{err: err, deliveries: n}
		default:
			return out, err
		}
		b.log.ErrorContext(m.Context(), "moving message to the poison topic", "message_uuid", m.UUID,
			"poison_topic", b.cfg.PoisonTopic, "err", err)
		return out, err
	}
}

// delivery returns which delivery of m this is: the broker's count when it
// set one, otherwise the bus's own.
func (b *Bus) delivery(m *message.Message, key string) int {
	stamped := m.Metadata.Get(DeliveriesKey)
	delete(m.Metadata, DeliveriesKey)
	if n, err := strconv.Atoi(stamped); err == nil && n > 0 {
		return n
	}
	b.countMu.Lock()
	defer b.countMu.Unlock()
	if len(b.deliveries) >= maxTracked {
		clear(b.deliveries)
	}
	b.deliveries[key]++
	return b.deliveries[key]
}

func (b *Bus) forget(key string) {
	b.countMu.Lock()
	defer b.countMu.Unlock()
	delete(b.deliveries, key)
}

func (b *Bus) trace(h message.HandlerFunc) message.HandlerFunc {
	return func(m *message.Message) ([]*message.Message, error) {
		name := message.HandlerNameFromCtx(m.Context())
		topic := message.SubscribeTopicFromCtx(m.Context())
		ctx := otel.GetTextMapPropagator().Extract(m.Context(), metadataCarrier(m.Metadata))
		ctx, span := otel.Tracer(scope).Start(ctx, "process "+topic, trace.WithSpanKind(trace.SpanKindConsumer),
			trace.WithAttributes(attribute.String("messaging.destination.name", topic), attribute.String("messaging.consumer.group.name", name),
				attribute.String("messaging.message.id", m.UUID)))
		defer span.End()
		if id := middleware.MessageCorrelationID(m); id != "" {
			ctx = requestid.With(ctx, id)
		}
		m.SetContext(ctx)
		out, err := h(m)
		if err != nil {
			span.SetStatus(codes.Error, err.Error())
		}
		return out, err
	}
}

// metadataCarrier lets OTel propagators read and write message metadata.
type metadataCarrier message.Metadata

func (c metadataCarrier) Get(key string) string { return c[key] }
func (c metadataCarrier) Set(key, value string) { c[key] = value }
func (c metadataCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}
