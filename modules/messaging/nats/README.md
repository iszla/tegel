# messaging/nats

NATS JetStream backend for [messaging](../README.md).

```go
bus := messaging.New(app, nats.New(app))
```

## Zero-config behaviour

- Connects to `nats://127.0.0.1:4222` at start and reconnects forever after that. Start fails if the server can't be reached within `connect_timeout`.
- **Topics are streams.** The first publish or subscribe creates a JetStream stream for the topic. The stream name is the topic with `.`, `*`, `>` and spaces replaced by `_`, so `orders.created` is stored in stream `orders_created` with subject `orders.created`. Messages survive broker and app restarts and are kept for `max_age` (7 days), acked or not; the limit is applied to existing streams as well.
- **Consumer groups are durable queue consumers** named `<group>_<topic>`. Every handler gets every message, replicas share the work, and a restarted app resumes where it left off: the consumer is created at subscribe and stays when the app stops, so messages published meanwhile wait for it. A new group (a handler added later) starts at messages published from then on; it doesn't replay the topic's history. Consumers created before this keep their old policy.
- Messages are acked explicitly. Without an ack within `ack_wait`, the server redelivers them. `ack_wait` is set on the consumer itself; a consumer created earlier with another ack wait (such as the server's 30s default) is updated at subscribe. The clock starts when the server delivers a message, so messages buffered behind a slow handler use it up too. Message IDs are tracked, so republishing the same message UUID is deduplicated within the stream's duplicate window.
- **Nacked messages come back after a delay:** `nak_delay` (1s) after the first delivery, doubling with each delivery up to `nak_max_delay` (1m), so a message that keeps failing doesn't spin. The server counts the deliveries, and messaging uses that count for `max_deliveries`, across replicas and restarts.
- Readiness check `nats` fails while the connection is down.

## Configuration (`nats` section)

| Key | Default |
|---|---|
| `url` | `nats://127.0.0.1:4222` (comma-separate several servers) |
| `connect_timeout` | `5s` |
| `stream_prefix` | | prefix for stream names, to share a server between services |
| `max_age` | `168h` | how long streams keep messages; `0` keeps them forever |
| `ack_wait` | `3m` (the consumer's ack wait on the server) |
| `nak_delay` | `1s` (wait before redelivering a nacked message, doubling per delivery) |
| `nak_max_delay` | `1m` |
| `subscribers` | `1` (concurrent consumers per handler) |
| `close_timeout` | `30s` |

Credentials and TLS: put them in the URL (`nats://user:pass@host:4222`, or `tls://…`). Startup errors name the servers with user and password hidden.
