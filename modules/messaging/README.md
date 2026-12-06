# messaging

Publish and consume messages through [Watermill](https://watermill.io). Retries, a poison topic, trace propagation, health and lifecycle are handled for you. The broker comes from a backend module:

| Backend | Module | |
|---|---|---|
| In-process | `messaging.NewInMemory()` | tests, single-instance apps that can lose in-flight messages |
| NATS JetStream | `messaging/nats` | self-hosted default |
| SQL (Postgres) | `messaging/sql` | no extra infrastructure; transactional outbox |
| Google Pub/Sub | `messaging/gcp` | |
| AWS SNS/SQS | `messaging/aws` | |

```go
broker := nats.New(app)            // construct the backend first: it starts first
bus := messaging.New(app, broker)

messaging.HandleJSON(bus, "send-receipt", "orders.created", func(ctx context.Context, o OrderCreated) error {
    return mailer.SendReceipt(ctx, o)
})

// anywhere, e.g. in an HTTP handler
err := bus.PublishJSON(ctx, "orders.created", OrderCreated{ID: id})
```

## Zero-config behaviour

- **Consumer groups:** each handler is a consumer group named `<app name>_<handler name>`. Every handler gets every message on its topic, and replicas of the same app share the work.
- **Only `serve` consumes:** CLI commands that start hooks (`migrate`, `users`, `jobs run`, …) can publish, but don't run handlers.
- **Retries:** a handler error is retried in-process with exponential backoff (3 retries, 100 ms → 10 s). After that the message is nacked, so the broker redelivers it.
- **Poison topic:** a message that has failed `max_deliveries` (5) deliveries, each with its retries, moves to the poison topic `tegel_messaging_poison` and is logged at error level. Nothing is lost and the topic keeps flowing: on the SQL broker, the messages behind a failing one wait only until it moves. The poisoned message keeps its payload and metadata, plus `reason_poisoned`, `topic_poisoned` and `handler_poisoned`. Fix the cause, then republish it from there.
- **Permanent errors:** wrap an error in `messaging.Permanent(err)` to skip retries and redeliveries: the message goes straight to the poison topic. Payloads that aren't valid JSON for `HandleJSON` count as permanent.
- **Panics** in handlers are recovered and treated as errors.
- **Counting deliveries:** NATS and SQS count deliveries on the server, so the limit holds across replicas and restarts. The other brokers (SQL, Pub/Sub, in-memory) are counted in the process, which starts over after a restart and per replica; a message can then get up to `max_deliveries` deliveries on each.
- **Timeout:** each handler call gets a 30 s context deadline.
- **Tracing:** `Publish` injects the W3C trace context into the message metadata, and handlers continue the trace with a consumer span. This uses the global OTel providers, which `modules/telemetry` installs. Without telemetry these are no-ops.
- **Correlation:** messages carry `correlation_id`, by default the publishing request's ID. Handler contexts expose it as the request ID, so logs from both sides line up.
- **Health:** the readiness check `messaging` fails if the router stops.
- **Shutdown:** handlers get up to `close_timeout` to finish in-flight messages.

## Configuration (`messaging` section)

| Key | Default |
|---|---|
| `retry.max_retries` | `3` |
| `retry.initial_interval` | `100ms` |
| `retry.max_interval` | `10s` |
| `retry.multiplier` | `2` |
| `max_deliveries` | `5` (deliveries before a failing message moves to `poison_topic`; at least 1) |
| `poison_topic` | `tegel_messaging_poison` |
| `handler_timeout` | `30s` (`0` disables) |
| `close_timeout` | `30s` |

A message can spend up to `(max_retries + 1) × handler_timeout` plus the backoff in its handler (about 2 minutes with the defaults). A broker that redelivers unacknowledged messages after a deadline (NATS `ack_wait`, SQL `ack_deadline`, SQS `visibility_timeout`, all `3m` by default) must wait longer than that, or the message would be handled twice at once; the app refuses to start otherwise.

## Escape hatches

- `bus.Handle(name, topic, func(*message.Message) error)` gives the raw Watermill message: payload, metadata, `Context()`.
- `bus.Publish(ctx, topic, msgs...)` sends raw messages. Use `messaging.NewMessage(payload)` to create them.

## Writing a backend

Implement `messaging.Broker`: `Publisher()` and `Subscriber(group)`, both valid once the backend's own start hook has run. If the broker redelivers unacknowledged messages after a deadline, also implement `messaging.Redeliverer`. If it counts deliveries, set `messaging.DeliveriesKey` in each received message's metadata to the count (this delivery included); the bus removes it before the handler runs. Then pass `messagingtest.Run` in an integration test against the real broker.
