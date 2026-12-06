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
}

// Validate checks the config.
func (c OutboxConfig) Validate() error {
	if c.Topic == "" {
		return errors.Join(c.Config.Validate(), errors.New("topic must not be empty"))
	}
	return c.Config.Validate()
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
	o := &Outbox{app: app, cfg: OutboxConfig{Config: DefaultConfig(), Topic: "tegel_outbox"}, db: database, bus: bus, wlog: watermill.NewSlogLogger(app.Logger("messaging.outbox"))}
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
	fwd, err := forwarder.NewForwarder(sub, out, o.wlog, forwarder.Config{ForwarderTopic: o.cfg.Topic})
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
