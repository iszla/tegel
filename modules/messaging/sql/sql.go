// Package sql is the PostgreSQL backend for modules/messaging, plus a
// transactional outbox that works with any backend.
package sql

import (
	"context"
	stdsql "database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ThreeDotsLabs/watermill"
	wmsql "github.com/ThreeDotsLabs/watermill-sql/v4/pkg/sql"
	"github.com/ThreeDotsLabs/watermill/components/forwarder"
	"github.com/ThreeDotsLabs/watermill/message"
	"github.com/ThreeDotsLabs/watermill/message/router/middleware"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db"
	"github.com/iszla/tegel/modules/messaging"
)

// Config is the messaging_sql config section, for the broker.
type Config struct {
	PollInterval  time.Duration `config:"poll_interval"`
	RetryInterval time.Duration `config:"retry_interval"`
	AckDeadline   time.Duration `config:"ack_deadline"`
}

// DefaultConfig returns the defaults.
func DefaultConfig() Config {
	return Config{PollInterval: time.Second, RetryInterval: time.Second, AckDeadline: 3 * time.Minute}
}

// Validate checks the config.
func (c Config) Validate() error {
	if c.PollInterval <= 0 || c.RetryInterval <= 0 || c.AckDeadline <= 0 {
		return errors.New("poll_interval, retry_interval and ack_deadline must be positive")
	}
	return nil
}

// OutboxConfig is the messaging_outbox config section.
type OutboxConfig struct {
	Config
	Topic string `config:"topic"`
	// MaxRetries is how often the forwarder retries a message the broker
	// rejects before moving it to PoisonTopic, so it can't stall the rest.
	MaxRetries  int    `config:"max_retries"`
	PoisonTopic string `config:"poison_topic"`
}

// Validate checks the config.
func (c OutboxConfig) Validate() error {
	errs := []error{c.Config.Validate()}
	if c.Topic == "" || c.PoisonTopic == "" {
		errs = append(errs, errors.New("topic and poison_topic must not be empty"))
	}
	if c.MaxRetries < 0 {
		errs = append(errs, errors.New("max_retries must not be negative"))
	}
	return errors.Join(errs...)
}

func requirePostgres(app *core.App, database *db.DB, what string) bool {
	if database.Dialect() != db.Postgres {
		app.AddError(fmt.Errorf("messaging/sql: the %s needs Postgres, not %s", what, database.Dialect()))
		return false
	}
	return true
}

func (c Config) subscriber(database *db.DB, group string, wlog watermill.LoggerAdapter) (message.Subscriber, error) {
	ack := c.AckDeadline
	return wmsql.NewSubscriber(wmsql.BeginnerFromStdSQL(database.SQL()), wmsql.SubscriberConfig{
		ConsumerGroup:    group,
		AckDeadline:      &ack,
		PollInterval:     c.PollInterval,
		ResendInterval:   c.RetryInterval,
		RetryInterval:    c.RetryInterval,
		SchemaAdapter:    wmsql.DefaultPostgreSQLSchema{},
		OffsetsAdapter:   wmsql.DefaultPostgreSQLOffsetsAdapter{},
		InitializeSchema: true,
	}, wlog)
}

// Broker keeps messages in Postgres tables (one per topic) and polls them.
// No extra infrastructure, at the cost of latency (poll_interval) and
// database load.
type Broker struct {
	cfg  Config
	db   *db.DB
	wlog watermill.LoggerAdapter
}

// New returns the broker on database, which must be Postgres. Pass it to
// messaging.New.
func New(app *core.App, database *db.DB) *Broker {
	b := &Broker{cfg: DefaultConfig(), db: database, wlog: watermill.NewSlogLogger(app.Logger("messaging.sql"))}
	if app.Bind("messaging_sql", &b.cfg) == nil {
		requirePostgres(app, database, "SQL broker")
	}
	return b
}

// Publisher implements messaging.Broker.
func (b *Broker) Publisher() (message.Publisher, error) {
	return wmsql.NewPublisher(wmsql.BeginnerFromStdSQL(b.db.SQL()), wmsql.PublisherConfig{
		SchemaAdapter: wmsql.DefaultPostgreSQLSchema{}, AutoInitializeSchema: true,
	}, b.wlog)
}

// Subscriber implements messaging.Broker.
func (b *Broker) Subscriber(group string) (message.Subscriber, error) {
	return b.cfg.subscriber(b.db, group, b.wlog)
}

// Outbox publishes messages inside a database transaction: they are sent
// to the bus's broker only if the transaction commits, so saving state and
// announcing it can't get out of step. A forwarder moves them from the
// outbox table to the broker, at least once.
type Outbox struct {
	app  *core.App
	cfg  OutboxConfig
	db   *db.DB
	bus  *messaging.Bus
	wlog watermill.LoggerAdapter

	mu  sync.Mutex
	fwd *forwarder.Forwarder
}

// NewOutbox creates the outbox on database (Postgres) for bus. Construct it
// after bus so the forwarder stops before the broker.
func NewOutbox(app *core.App, database *db.DB, bus *messaging.Bus) *Outbox {
	cfg := OutboxConfig{Config: DefaultConfig(), Topic: "tegel_outbox", MaxRetries: 3, PoisonTopic: "tegel_outbox_poison"}
	o := &Outbox{app: app, cfg: cfg, db: database, bus: bus, wlog: watermill.NewSlogLogger(app.Logger("messaging.outbox"))}
	if app.Bind("messaging_outbox", &o.cfg) != nil || !requirePostgres(app, database, "outbox") {
		return o
	}
	app.Hook(core.Hook{Name: "messaging.outbox", Start: o.start, Stop: o.stop})
	return o
}

func (o *Outbox) start(ctx context.Context) error {
	// The forwarder's subscription creates the outbox table, so
	// transactional publishes never have to.
	sub, err := o.cfg.subscriber(o.db, "tegel_forwarder", o.wlog)
	if err != nil {
		return err
	}
	if o.app.CommandName() != "serve" {
		// CLI commands can write to the outbox; a serving instance
		// forwards what they wrote.
		return errors.Join(sub.(message.SubscribeInitializer).SubscribeInitialize(o.cfg.Topic), sub.Close())
	}
	out, err := busPublisher(o.bus)
	if err != nil {
		return err
	}
	poison, err := o.poisonMiddleware()
	if err != nil {
		return err
	}
	fwd, err := forwarder.NewForwarder(sub, out, o.wlog, forwarder.Config{
		ForwarderTopic: o.cfg.Topic,
		Middlewares: []message.HandlerMiddleware{poison, middleware.Retry{
			MaxRetries:      o.cfg.MaxRetries,
			InitialInterval: o.cfg.RetryInterval,
			Multiplier:      2,
			Logger:          o.wlog,
		}.Middleware},
	})
	if err != nil {
		return err
	}
	o.mu.Lock()
	o.fwd = fwd
	o.mu.Unlock()
	runCtx := context.WithoutCancel(ctx)
	go func() {
		if err := fwd.Run(runCtx); err != nil {
			o.wlog.Error("outbox forwarder stopped", err, nil)
		}
	}()
	select {
	case <-fwd.Running():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// poisonMiddleware moves a message the forwarder still can't publish after
// its retries to the poison topic, a table in the same database, and acks
// it: all outbox messages share one ordered topic, so one the broker
// always rejects would otherwise stall every message behind it.
func (o *Outbox) poisonMiddleware() (message.HandlerMiddleware, error) {
	pub, err := wmsql.NewPublisher(wmsql.BeginnerFromStdSQL(o.db.SQL()), wmsql.PublisherConfig{
		SchemaAdapter: wmsql.DefaultPostgreSQLSchema{}, AutoInitializeSchema: true,
	}, o.wlog)
	if err != nil {
		return nil, err
	}
	poison, err := middleware.PoisonQueue(pub, o.cfg.PoisonTopic)
	if err != nil {
		return nil, err
	}
	return func(h message.HandlerFunc) message.HandlerFunc {
		logged := func(msg *message.Message) ([]*message.Message, error) {
			msgs, err := h(msg)
			if err != nil {
				o.wlog.Error("outbox message not forwarded, moved to the poison topic", err, watermill.LogFields{
					"uuid": msg.UUID, "poison_topic": o.cfg.PoisonTopic,
				})
			}
			return msgs, err
		}
		return poison(logged)
	}, nil
}

func (o *Outbox) stop(context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fwd == nil {
		return nil
	}
	return o.fwd.Close()
}

// Publish stores messages for topic in tx. They reach the broker after tx
// commits.
func (o *Outbox) Publish(ctx context.Context, tx *stdsql.Tx, topic string, msgs ...*message.Message) error {
	inner, err := wmsql.NewPublisher(wmsql.TxFromStdSQL(tx), wmsql.PublisherConfig{SchemaAdapter: wmsql.DefaultPostgreSQLSchema{}}, o.wlog)
	if err != nil {
		return err
	}
	pub := forwarder.NewPublisher(inner, forwarder.PublisherConfig{ForwarderTopic: o.cfg.Topic})
	return o.bus.PublishWith(ctx, pub, topic, msgs...)
}

// PublishJSON stores v as a JSON message for topic in tx.
func (o *Outbox) PublishJSON(ctx context.Context, tx *stdsql.Tx, topic string, v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("messaging/sql: encoding %s message: %w", topic, err)
	}
	return o.Publish(ctx, tx, topic, messaging.NewMessage(payload))
}

// busPublisher forwards to the bus's broker without adding new trace or
// correlation metadata: the messages already carry the originals.
func busPublisher(bus *messaging.Bus) (message.Publisher, error) {
	return bus.Broker().Publisher()
}

// RedeliverAfter implements messaging.Redeliverer: an unacknowledged
// message goes to another consumer after this long.
func (b *Broker) RedeliverAfter() time.Duration { return b.cfg.AckDeadline }
