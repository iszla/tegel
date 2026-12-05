// Package nats is the NATS JetStream backend for modules/messaging.
package nats

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ThreeDotsLabs/watermill"
	wmnats "github.com/ThreeDotsLabs/watermill-nats/v2/pkg/nats"
	"github.com/ThreeDotsLabs/watermill/message"
	natsgo "github.com/nats-io/nats.go"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/health"
)

// Config is the nats config section.
type Config struct {
	URL            string        `koanf:"url"`
	ConnectTimeout time.Duration `koanf:"connect_timeout"`
	// StreamPrefix is prepended to every stream name, to share a server
	// between services.
	StreamPrefix string        `koanf:"stream_prefix"`
	AckWait      time.Duration `koanf:"ack_wait"`
	Subscribers  int           `koanf:"subscribers"`
	CloseTimeout time.Duration `koanf:"close_timeout"`
}

// DefaultConfig returns the defaults.
func DefaultConfig() Config {
	return Config{
		URL: natsgo.DefaultURL, ConnectTimeout: 5 * time.Second,
		AckWait: 3 * time.Minute, Subscribers: 1, CloseTimeout: 30 * time.Second,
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
		return fmt.Errorf("nats: connecting to %s: %w", b.cfg.URL, err)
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
	if _, err := b.js.StreamInfo(name); errors.Is(err, natsgo.ErrStreamNotFound) {
		if _, err := b.js.AddStream(&natsgo.StreamConfig{Name: name, Subjects: []string{topic}}); err != nil && !errors.Is(err, natsgo.ErrStreamNameAlreadyInUse) {
			return fmt.Errorf("nats: creating stream %s: %w", name, err)
		}
	} else if err != nil {
		return fmt.Errorf("nats: stream %s: %w", name, err)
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
// load-balanced consumer per topic.
func (b *Broker) Subscriber(group string) (message.Subscriber, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn == nil {
		return nil, errors.New("nats: not started")
	}
	consumer := func(topic string) string { return StreamName("", group+"_"+topic) }
	sub, err := wmnats.NewSubscriberWithNatsConn(b.conn, wmnats.SubscriberSubscriptionConfig{
		Unmarshaler:      &wmnats.NATSMarshaler{},
		SubscribersCount: b.cfg.Subscribers,
		AckWaitTimeout:   b.cfg.AckWait,
		CloseTimeout:     b.cfg.CloseTimeout,
		SubjectCalculator: func(_, topic string) *wmnats.SubjectDetail {
			return &wmnats.SubjectDetail{Primary: topic, QueueGroup: consumer(topic)}
		},
		JetStream: wmnats.JetStreamConfig{
			SubscribeOptions:  []natsgo.SubOpt{natsgo.AckExplicit(), natsgo.DeliverAll()},
			DurableCalculator: func(_, topic string) string { return consumer(topic) },
		},
	}, b.wlog)
	if err != nil {
		return nil, fmt.Errorf("nats: subscriber: %w", err)
	}
	b.subs = append(b.subs, sub)
	return &subscriber{b: b, sub: sub}, nil
}

type subscriber struct {
	b   *Broker
	sub *wmnats.Subscriber
}

func (s *subscriber) Subscribe(ctx context.Context, topic string) (<-chan *message.Message, error) {
	if err := s.b.ensureStream(topic); err != nil {
		return nil, err
	}
	return s.sub.Subscribe(ctx, topic)
}

func (s *subscriber) Close() error { return s.sub.Close() }

// RedeliverAfter implements messaging.Redeliverer: an unacknowledged
// message goes to another consumer after this long.
func (b *Broker) RedeliverAfter() time.Duration { return b.cfg.AckWait }
