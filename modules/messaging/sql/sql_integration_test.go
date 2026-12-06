//go:build integration

package sql_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/ThreeDotsLabs/watermill/message"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/messaging"
	"github.com/iszla/tegel/modules/messaging/messagingtest"
	msgsql "github.com/iszla/tegel/modules/messaging/sql"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

// fastBroker and fastOutbox shorten polling. Each sets only its own
// section: the app rejects env vars for a section nothing binds.
func fastBroker(env ...string) []string {
	return append(env, "TEGEL_MESSAGING_SQL_POLL_INTERVAL=50ms", "TEGEL_MESSAGING_SQL_RETRY_INTERVAL=50ms")
}

func fastOutbox(env ...string) []string {
	return append(env, "TEGEL_MESSAGING_OUTBOX_POLL_INTERVAL=50ms", "TEGEL_MESSAGING_OUTBOX_RETRY_INTERVAL=50ms")
}

func TestConformance(t *testing.T) {
	dsn := containers.Postgres(t)
	messagingtest.Run(t, func(t *testing.T, env ...string) (*core.App, *messaging.Bus) {
		app := tegeltest.New(t, tegeltest.WithEnv(fastBroker(append(env, "TEGEL_DB_URL="+dsn)...)...))
		return app, messaging.New(app, msgsql.New(app, postgres.New(app)))
	})
}

type event struct {
	ID string `json:"id"`
}

func TestOutboxPublishesOnlyCommittedMessages(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv(fastOutbox("TEGEL_DB_URL="+containers.Postgres(t))...))
	db := postgres.New(app)
	bus := messaging.New(app, messaging.NewInMemory()) // the real broker could be NATS, Pub/Sub, …
	outbox := msgsql.NewOutbox(app, db, bus)
	got := make(chan string, 4)
	messaging.HandleJSON(bus, "receiver", "orders.created", func(_ context.Context, e event) error {
		got <- e.ID
		return nil
	})
	tegeltest.Start(t, app)

	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE orders (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	save := func(id string, fail bool) error {
		return db.Tx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `INSERT INTO orders (id) VALUES ($1)`, id); err != nil {
				return err
			}
			if err := outbox.PublishJSON(ctx, tx, "orders.created", event{ID: id}); err != nil {
				return err
			}
			if fail {
				return errors.New("rolled back")
			}
			return nil
		})
	}
	if err := save("rolled-back", true); err == nil {
		t.Fatal("expected rollback")
	}
	if err := save("o-1", false); err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-got:
		if id != "o-1" {
			t.Fatalf("got %s", id)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("committed message not forwarded")
	}
	select {
	case id := <-got:
		t.Fatalf("unexpected message %s", id)
	case <-time.After(300 * time.Millisecond):
	}
}

// A CLI command can write to the outbox on a fresh database, but only a
// serving instance forwards: the message waits for it.
func TestOutboxForwardsOnlyWhenServing(t *testing.T) {
	dsn := containers.Postgres(t)
	ctx := context.Background()

	cli := tegeltest.New(t, tegeltest.WithEnv(fastOutbox("TEGEL_DB_URL="+dsn)...), tegeltest.WithCoreOptions(core.WithArgs([]string{"oneoff"})))
	cliDB := postgres.New(cli)
	cliBus := messaging.New(cli, messaging.NewInMemory())
	cliOutbox := msgsql.NewOutbox(cli, cliDB, cliBus)
	cli.Command(core.Command{Name: "oneoff", WithHooks: true, Run: func(ctx context.Context, _ []string) error {
		sub, err := cliBus.Broker().Subscriber("watch")
		if err != nil {
			return err
		}
		forwarded, err := sub.Subscribe(ctx, "orders.created")
		if err != nil {
			return err
		}
		if err := cliDB.Tx(ctx, func(tx *sql.Tx) error {
			return cliOutbox.PublishJSON(ctx, tx, "orders.created", event{ID: "from-cli"})
		}); err != nil {
			return err
		}
		select {
		case <-forwarded:
			return errors.New("the outbox forwarder ran during a CLI command")
		case <-time.After(500 * time.Millisecond):
			return nil
		}
	}})
	if err := cli.RunContext(ctx); err != nil {
		t.Fatal(err)
	}

	app := tegeltest.New(t, tegeltest.WithEnv(fastOutbox("TEGEL_DB_URL="+dsn)...))
	db := postgres.New(app)
	bus := messaging.New(app, messaging.NewInMemory())
	msgsql.NewOutbox(app, db, bus)
	got := make(chan string, 1)
	messaging.HandleJSON(bus, "receiver", "orders.created", func(_ context.Context, e event) error {
		got <- e.ID
		return nil
	})
	tegeltest.Start(t, app)
	select {
	case id := <-got:
		if id != "from-cli" {
			t.Fatalf("got %s", id)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("message from the CLI not forwarded by the serving instance")
	}
}

// rejectingBroker is an in-memory broker that refuses to publish to one
// topic, like a NATS subject without a stream.
type rejectingBroker struct {
	*messaging.InMemory
	topic string
}

func (b rejectingBroker) Publisher() (message.Publisher, error) {
	pub, err := b.InMemory.Publisher()
	return rejectingPublisher{Publisher: pub, topic: b.topic}, err
}

type rejectingPublisher struct {
	message.Publisher
	topic string
}

func (p rejectingPublisher) Publish(topic string, msgs ...*message.Message) error {
	if topic == p.topic {
		return errors.New("no stream for " + topic)
	}
	return p.Publisher.Publish(topic, msgs...)
}

// A message the broker keeps rejecting goes to the outbox's poison topic
// after a few retries, so the messages behind it still get through.
func TestOutboxMessageTheBrokerRejectsDoesNotBlockTheOthers(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv(fastOutbox("TEGEL_DB_URL="+containers.Postgres(t))...))
	db := postgres.New(app)
	bus := messaging.New(app, rejectingBroker{InMemory: messaging.NewInMemory(), topic: "orders created"})
	outbox := msgsql.NewOutbox(app, db, bus)
	got := make(chan string, 4)
	messaging.HandleJSON(bus, "receiver", "orders.created", func(_ context.Context, e event) error {
		got <- e.ID
		return nil
	})
	tegeltest.Start(t, app)

	ctx := context.Background()
	for _, topic := range []string{"orders created", "orders.created"} {
		if err := db.Tx(ctx, func(tx *sql.Tx) error { return outbox.PublishJSON(ctx, tx, topic, event{ID: topic}) }); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case id := <-got:
		if id != "orders.created" {
			t.Fatalf("got %s", id)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("a rejected message blocks the outbox")
	}
	var poisoned int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM watermill_tegel_outbox_poison`).Scan(&poisoned); err != nil || poisoned != 1 {
		t.Fatalf("%d poisoned messages, %v", poisoned, err)
	}
}
