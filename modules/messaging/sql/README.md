# messaging/sql

PostgreSQL backend for [messaging](../README.md), plus a **transactional outbox** that works with any backend.

## Broker

```go
pg := postgres.New(app)
bus := messaging.New(app, msgsql.New(app, pg))
```

- Each topic is a table (`watermill_<topic>`), created on first use. This is the one module that still creates tables itself (Watermill's schema adapter does it), so they don't appear in the service's `migrations/`. Consumer groups track their offsets in `watermill_offsets_<topic>`.
- Subscribers poll every `poll_interval`. Expect up to a second of latency by default, plus some load on the database. Good when you already run Postgres and don't want another piece of infrastructure.
- **Order and failures:** a consumer group reads a topic in order. A nacked message is resent every `retry_interval`, and the messages behind it wait, until it succeeds or reaches messaging's `max_deliveries` and moves to the poison topic (a table like any other topic).
- Postgres only. SQLite isn't supported, and startup fails with a clear error. Use `messaging.NewInMemory()` or NATS with SQLite.

## Outbox

Saving state and publishing an event must not get out of step. The outbox writes messages in the same transaction as your data, and a forwarder moves them to the real broker once the transaction commits:

```go
bus := messaging.New(app, nats.New(app)) // any broker
outbox := msgsql.NewOutbox(app, pg, bus)

err := pg.Tx(ctx, func(tx *sql.Tx) error {
    if _, err := store.New(tx).CreateOrder(ctx, params); err != nil {
        return err
    }
    return outbox.PublishJSON(ctx, tx, "orders.created", OrderCreated{ID: id})
})
```

- Messages reach the broker **only if the transaction commits**, at least once. Consumers should be idempotent: the message UUID is stable across redeliveries.
- Trace context and correlation ID are captured when `Publish` is called, so the consumer's span links to the request that wrote the data.
- The forwarder runs on every serving replica as one consumer group, so each message is forwarded once. CLI commands that start hooks (`migrate`, `users`, …) can write to the outbox but don't forward; a serving instance does.
- All outbox messages share one ordered queue. A message the broker keeps rejecting (an unknown NATS stream, a missing SQS queue) is retried `max_retries` times, starting at `retry_interval` and doubling, then moved to `poison_topic` (table `watermill_<poison_topic>` in the same database) and logged as an error, so the messages behind it still get through. Fix the cause, then republish it from there.
- Construct the outbox after the bus, so on shutdown the forwarder stops before the broker.

## Configuration

`messaging_sql` (broker) and `messaging_outbox` (forwarder) accept the same keys. The outbox also has `topic`, `max_retries` and `poison_topic`.

| Key | Default |
|---|---|
| `poll_interval` | `1s` |
| `retry_interval` | `1s` |
| `ack_deadline` | `3m` |
| `topic` (outbox only) | `tegel_outbox` |
| `max_retries` (outbox only) | `3` (retries before a message goes to `poison_topic`) |
| `poison_topic` (outbox only) | `tegel_outbox_poison` |
