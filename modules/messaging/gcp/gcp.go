// Package gcp is the Google Cloud Pub/Sub backend for modules/messaging.
package gcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ThreeDotsLabs/watermill"
	"github.com/ThreeDotsLabs/watermill-googlecloud/v2/pkg/googlecloud"
	"github.com/ThreeDotsLabs/watermill/message"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/iszla/tegel/core"
)

// Config is the gcp_pubsub config section.
type Config struct {
	ProjectID string `config:"project_id"`
	// EmulatorHost (host:port) talks to the Pub/Sub emulator without
	// credentials. PUBSUB_EMULATOR_HOST works too.
	EmulatorHost string `config:"emulator_host"`
	// CreateResources creates missing topics and subscriptions.
	CreateResources bool          `config:"create_resources"`
	ConnectTimeout  time.Duration `config:"connect_timeout"`
	PublishTimeout  time.Duration `config:"publish_timeout"`
}

// DefaultConfig returns the defaults.
func DefaultConfig() Config {
	return Config{CreateResources: true, ConnectTimeout: 10 * time.Second, PublishTimeout: 10 * time.Second}
}

// Validate checks the config.
func (c Config) Validate() error {
	var errs []error
	if c.ProjectID == "" {
		errs = append(errs, errors.New("project_id is required"))
	}
	if c.ConnectTimeout <= 0 || c.PublishTimeout <= 0 {
		errs = append(errs, errors.New("connect_timeout and publish_timeout must be positive"))
	}
	return errors.Join(errs...)
}

// Broker publishes to Pub/Sub topics and consumes through one subscription
// per consumer group and topic.
type Broker struct {
	cfg  Config
	wlog watermill.LoggerAdapter

	mu   sync.Mutex
	pub  *googlecloud.Publisher
	subs []*googlecloud.Subscriber
}

// New configures the broker. Credentials come from Application Default
// Credentials. Pass it to messaging.New.
func New(app *core.App) *Broker {
	b := &Broker{cfg: DefaultConfig(), wlog: watermill.NewSlogLogger(app.Logger("messaging.gcp"))}
	if err := app.Bind("gcp_pubsub", &b.cfg); err != nil {
		return b
	}
	app.Hook(core.Hook{Name: "gcp_pubsub", Start: b.start, Stop: b.stop})
	return b
}

func (b *Broker) clientOptions() []option.ClientOption {
	if b.cfg.EmulatorHost == "" {
		return nil
	}
	return []option.ClientOption{
		option.WithEndpoint(b.cfg.EmulatorHost),
		option.WithoutAuthentication(),
		option.WithGRPCDialOption(grpc.WithTransportCredentials(insecure.NewCredentials())),
	}
}

func (b *Broker) start(context.Context) error {
	pub, err := googlecloud.NewPublisher(googlecloud.PublisherConfig{
		ProjectID:                 b.cfg.ProjectID,
		DoNotCreateTopicIfMissing: !b.cfg.CreateResources,
		ConnectTimeout:            b.cfg.ConnectTimeout,
		PublishTimeout:            b.cfg.PublishTimeout,
		ClientOptions:             b.clientOptions(),
	}, b.wlog)
	if err != nil {
		return fmt.Errorf("gcp pubsub: publisher: %w", err)
	}
	b.mu.Lock()
	b.pub = pub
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
		errs = append(errs, b.pub.Close())
		b.pub = nil
	}
	return errors.Join(errs...)
}

// Publisher implements messaging.Broker.
func (b *Broker) Publisher() (message.Publisher, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pub == nil {
		return nil, errors.New("gcp pubsub: not started")
	}
	return nopClose{b.pub}, nil
}

type nopClose struct{ message.Publisher }

func (nopClose) Close() error { return nil } // the broker owns it

// SubscriptionName is the subscription used by group for topic.
func SubscriptionName(group, topic string) string {
	name := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("-_.~+%", r):
			return r
		}
		return '_'
	}, group+"_"+topic)
	if name[0] < 'A' || (name[0] > 'Z' && name[0] < 'a') || name[0] > 'z' {
		name = "s" + name
	}
	return name
}

// Subscriber implements messaging.Broker.
func (b *Broker) Subscriber(group string) (message.Subscriber, error) {
	sub, err := googlecloud.NewSubscriber(googlecloud.SubscriberConfig{
		ProjectID:                        b.cfg.ProjectID,
		GenerateSubscriptionName:         func(topic string) string { return SubscriptionName(group, topic) },
		DoNotCreateSubscriptionIfMissing: !b.cfg.CreateResources,
		DoNotCreateTopicIfMissing:        !b.cfg.CreateResources,
		ConnectTimeout:                   b.cfg.ConnectTimeout,
		ClientOptions:                    b.clientOptions(),
	}, b.wlog)
	if err != nil {
		return nil, fmt.Errorf("gcp pubsub: subscriber: %w", err)
	}
	b.mu.Lock()
	b.subs = append(b.subs, sub)
	b.mu.Unlock()
	return sub, nil
}
