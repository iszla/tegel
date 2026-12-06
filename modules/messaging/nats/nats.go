// Package nats is the NATS JetStream backend for modules/messaging.
package nats

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ThreeDotsLabs/watermill"
	wmnats "github.com/ThreeDotsLabs/watermill-nats/v2/pkg/nats"
	"github.com/ThreeDotsLabs/watermill/message"
	natsgo "github.com/nats-io/nats.go"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/health"
	"github.com/iszla/tegel/modules/messaging"
)

// Config is the nats config section.
type Config struct {
	URL            string        `config:"url"`
	ConnectTimeout time.Duration `config:"connect_timeout"`
	// StreamPrefix is prepended to every stream name, to share a server
	// between services.
	StreamPrefix string        `config:"stream_prefix"`
	AckWait      time.Duration `config:"ack_wait"`
	// MaxAge is how long a stream keeps messages, acked or not. Zero keeps
	// them forever. Applied to existing streams too.
	MaxAge time.Duration `config:"max_age"`
	// NakDelay is how long the server waits before redelivering a nacked
	// message the first time; it doubles with each delivery, up to
	// NakMaxDelay.
	NakDelay     time.Duration `config:"nak_delay"`
	NakMaxDelay  time.Duration `config:"nak_max_delay"`
	Subscribers  int           `config:"subscribers"`
	CloseTimeout time.Duration `config:"close_timeout"`
}

// DefaultConfig returns the defaults.
func DefaultConfig() Config {
	return Config{
		URL: natsgo.DefaultURL, ConnectTimeout: 5 * time.Second,
		AckWait: 3 * time.Minute, MaxAge: 7 * 24 * time.Hour, NakDelay: time.Second, NakMaxDelay: time.Minute,
		Subscribers: 1, CloseTimeout: 30 * time.Second,
	}
}

// Validate checks the config.
func (c Config) Validate() error {
	var errs []error
	if c.URL == "" {
		errs = append(errs, errors.New("url is required"))
	}
	if c.ConnectTimeout <= 0 || c.AckWait <= 0 || c.CloseTimeout <= 0 {
		errs = append(errs, errors.New("connect_timeout, ack_wait and close_timeout must be positive"))
	}
	if c.MaxAge < 0 {
		errs = append(errs, errors.New("max_age must not be negative"))
	}
	if c.NakDelay <= 0 || c.NakMaxDelay < c.NakDelay {
		errs = append(errs, errors.New("nak delays must satisfy 0 < nak_delay <= nak_max_delay"))
	}
	if c.Subscribers < 1 {
		errs = append(errs, errors.New("subscribers must be at least 1"))
	}
	if strings.ContainsAny(c.StreamPrefix, ".*> ") {
		errs = append(errs, fmt.Errorf("stream_prefix %q must not contain '.', '*', '>' or spaces", c.StreamPrefix))
	}
	return errors.Join(errs...)
}

// Broker connects to NATS when the app starts. Each topic is a JetStream
// stream (created on first use) and each consumer group a durable consumer,
// so messages survive restarts.
type Broker struct {
	cfg  Config
	wlog watermill.LoggerAdapter

	mu      sync.Mutex
	conn    *natsgo.Conn
	js      natsgo.JetStreamContext
	pub     *wmnats.Publisher
	subs    []*wmnats.Subscriber
	streams map[string]bool
}

// New configures the broker. Pass it to messaging.New.
func New(app *core.App) *Broker {
	b := &Broker{cfg: DefaultConfig(), wlog: watermill.NewSlogLogger(app.Logger("messaging.nats")), streams: map[string]bool{}}
	if err := app.Bind("nats", &b.cfg); err != nil {
		return b
	}
	app.Hook(core.Hook{Name: "nats", Start: b.start, Stop: b.stop})
	app.Health().Add(health.Check{Name: "nats", Func: func(context.Context) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.conn != nil && !b.conn.IsConnected() {
			return fmt.Errorf("nats connection is %s", b.conn.Status())
		}
		return nil
	}})
	return b
}

// redactUserinfo hides user and password in a server list such as
// nats://user:pass@a:4222,nats://user:pass@b:4222, parsed or not.
func redactUserinfo(urls string) string {
	parts := strings.Split(urls, ",")
	for i, p := range parts {
		scheme, rest, ok := strings.Cut(strings.TrimSpace(p), "://")
		if !ok {
			scheme, rest = "", strings.TrimSpace(p)
		} else {
			scheme += "://"
		}
		if at := strings.LastIndex(rest, "@"); at >= 0 {
			rest = "xxxxx" + rest[at:]
		}
		parts[i] = scheme + rest
	}
	return strings.Join(parts, ",")
}

// StreamName is the JetStream stream used for topic.
func StreamName(prefix, topic string) string {
	name := strings.NewReplacer(".", "_", "*", "_", ">", "_", " ", "_").Replace(topic)
	if prefix != "" {
		name = prefix + "_" + name
	}
	return name
}

func (b *Broker) start(context.Context) error {
	conn, err := natsgo.Connect(b.cfg.URL, natsgo.Timeout(b.cfg.ConnectTimeout), natsgo.MaxReconnects(-1))
	if err != nil {
		return fmt.Errorf("nats: connecting to %s: %w", redactUserinfo(b.cfg.URL), err)
	}
	js, err := conn.JetStream()
	if err != nil {
		conn.Close()
		return fmt.Errorf("nats: jetstream: %w", err)
	}
	pub, err := wmnats.NewPublisherWithNatsConn(conn, wmnats.PublisherPublishConfig{
		Marshaler:         &wmnats.NATSMarshaler{},
		SubjectCalculator: wmnats.DefaultSubjectCalculator,
		JetStream:         wmnats.JetStreamConfig{TrackMsgID: true},
	}, b.wlog)
	if err != nil {
		conn.Close()
		return fmt.Errorf("nats: publisher: %w", err)
	}
	b.mu.Lock()
	b.conn, b.js, b.pub = conn, js, pub
	b.mu.Unlock()
	return nil
}

func (b *Broker) stop(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	var errs []error
	for _, s := range b.subs {
		errs = append(errs, s.Close())
	}
	b.subs = nil
	if b.pub != nil {
		errs = append(errs, b.pub.Close()) // also closes the connection
		b.pub = nil
	}
	return errors.Join(errs...)
}

// ensureStream creates the stream for topic unless it exists.
func (b *Broker) ensureStream(topic string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.streams[topic] {
		return nil
	}
	name := StreamName(b.cfg.StreamPrefix, topic)
	info, err := b.js.StreamInfo(name)
	switch {
	case errors.Is(err, natsgo.ErrStreamNotFound):
		if _, err := b.js.AddStream(&natsgo.StreamConfig{Name: name, Subjects: []string{topic}, MaxAge: b.cfg.MaxAge}); err != nil && !errors.Is(err, natsgo.ErrStreamNameAlreadyInUse) {
			return fmt.Errorf("nats: creating stream %s: %w", name, err)
		}
	case err != nil:
		return fmt.Errorf("nats: stream %s: %w", name, err)
	case info.Config.MaxAge != b.cfg.MaxAge:
		cfg := info.Config
		cfg.MaxAge = b.cfg.MaxAge
		if _, err := b.js.UpdateStream(&cfg); err != nil {
			return fmt.Errorf("nats: setting max_age of stream %s: %w", name, err)
		}
	}
	b.streams[topic] = true
	return nil
}

// Publisher implements messaging.Broker.
func (b *Broker) Publisher() (message.Publisher, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pub == nil {
		return nil, errors.New("nats: not started")
	}
	return &publisher{b: b}, nil
}

type publisher struct{ b *Broker }

func (p *publisher) Publish(topic string, msgs ...*message.Message) error {
	if err := p.b.ensureStream(topic); err != nil {
		return err
	}
	return p.b.pub.Publish(topic, msgs...)
}

func (p *publisher) Close() error { return nil } // the broker owns the connection

// Subscriber implements messaging.Broker: group becomes a durable,
// load-balanced consumer per topic. A new consumer starts at messages
// published from then on; an existing one resumes where it left off.
func (b *Broker) Subscriber(group string) (message.Subscriber, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn == nil {
		return nil, errors.New("nats: not started")
	}
	return &subscriber{b: b, group: group}, nil
}

type subscriber struct {
	b     *Broker
	group string

	mu   sync.Mutex
	subs []*wmnats.Subscriber
}

// prepareConsumer creates durable unless it exists and returns its deliver
// policy: an existing consumer keeps its own (nats.go refuses a
// subscription whose policy differs) and new ones start at new messages.
// The consumer is created here, not by the subscription, because nats.go
// deletes a consumer it created when the subscription ends, and with it
// the messages published while the app is down. An existing consumer with
// another ack wait, such as the server's 30s default, is updated to
// ack_wait, since nats.go refuses that mismatch too.
func (b *Broker) prepareConsumer(stream, durable string) (natsgo.SubOpt, error) {
	info, err := b.js.ConsumerInfo(stream, durable)
	if errors.Is(err, natsgo.ErrConsumerNotFound) {
		info, err = b.js.AddConsumer(stream, &natsgo.ConsumerConfig{
			Durable: durable, DeliverSubject: natsgo.NewInbox(), DeliverGroup: durable,
			DeliverPolicy: natsgo.DeliverNewPolicy, AckPolicy: natsgo.AckExplicitPolicy, AckWait: b.cfg.AckWait,
		})
		if err != nil {
			// Another replica may have created it first.
			info, err = b.js.ConsumerInfo(stream, durable)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("nats: consumer %s: %w", durable, err)
	}
	if info.Config.AckWait != b.cfg.AckWait {
		cfg := info.Config
		cfg.AckWait = b.cfg.AckWait
		if _, err := b.js.UpdateConsumer(stream, &cfg); err != nil {
			return nil, fmt.Errorf("nats: consumer %s: setting ack wait: %w", durable, err)
		}
	}
	switch info.Config.DeliverPolicy {
	case natsgo.DeliverNewPolicy:
		return natsgo.DeliverNew(), nil
	case natsgo.DeliverLastPolicy:
		return natsgo.DeliverLast(), nil
	case natsgo.DeliverLastPerSubjectPolicy:
		return natsgo.DeliverLastPerSubject(), nil
	case natsgo.DeliverByStartSequencePolicy:
		return natsgo.StartSequence(info.Config.OptStartSeq), nil
	case natsgo.DeliverByStartTimePolicy:
		return natsgo.StartTime(*info.Config.OptStartTime), nil
	default:
		return natsgo.DeliverAll(), nil
	}
}

func (s *subscriber) Subscribe(ctx context.Context, topic string) (<-chan *message.Message, error) {
	b := s.b
	if err := b.ensureStream(topic); err != nil {
		return nil, err
	}
	consumer := StreamName("", s.group+"_"+topic)
	deliver, err := b.prepareConsumer(StreamName(b.cfg.StreamPrefix, topic), consumer)
	if err != nil {
		return nil, err
	}
	sub, err := wmnats.NewSubscriberWithNatsConn(b.conn, wmnats.SubscriberSubscriptionConfig{
		Unmarshaler:      countingUnmarshaler{},
		NakDelay:         backoff{initial: b.cfg.NakDelay, max: b.cfg.NakMaxDelay},
		SubscribersCount: b.cfg.Subscribers,
		AckWaitTimeout:   b.cfg.AckWait,
		CloseTimeout:     b.cfg.CloseTimeout,
		SubjectCalculator: func(_, topic string) *wmnats.SubjectDetail {
			return &wmnats.SubjectDetail{Primary: topic, QueueGroup: consumer}
		},
		JetStream: wmnats.JetStreamConfig{
			SubscribeOptions:  []natsgo.SubOpt{natsgo.AckExplicit(), natsgo.AckWait(b.cfg.AckWait), deliver},
			DurableCalculator: func(string, string) string { return consumer },
		},
	}, b.wlog)
	if err != nil {
		return nil, fmt.Errorf("nats: subscriber: %w", err)
	}
	s.mu.Lock()
	s.subs = append(s.subs, sub)
	s.mu.Unlock()
	b.mu.Lock()
	b.subs = append(b.subs, sub)
	b.mu.Unlock()
	return sub.Subscribe(ctx, topic)
}

func (s *subscriber) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for _, sub := range s.subs {
		errs = append(errs, sub.Close())
	}
	s.subs = nil
	return errors.Join(errs...)
}

// countingUnmarshaler passes the server's delivery count on to the bus
// (messaging.DeliveriesKey), so max_deliveries holds across replicas and
// restarts.
type countingUnmarshaler struct{ wmnats.NATSMarshaler }

func (u countingUnmarshaler) Unmarshal(m *natsgo.Msg) (*message.Message, error) {
	msg, err := u.NATSMarshaler.Unmarshal(m)
	if err != nil {
		return nil, err
	}
	if meta, err := m.Metadata(); err == nil {
		msg.Metadata.Set(messaging.DeliveriesKey, strconv.FormatUint(meta.NumDelivered, 10))
	}
	return msg, nil
}

// backoff delays the redelivery of a nacked message: initial after the
// first delivery, doubling up to max.
type backoff struct{ initial, max time.Duration }

func (d backoff) WaitTime(delivered uint64) time.Duration {
	wait := d.initial
	for i := uint64(1); i < delivered && wait < d.max; i++ {
		wait *= 2
	}
	return min(wait, d.max)
}

// RedeliverAfter implements messaging.Redeliverer: an unacknowledged
// message goes to another consumer after this long.
func (b *Broker) RedeliverAfter() time.Duration { return b.cfg.AckWait }
