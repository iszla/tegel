# webhooks

Signed outgoing events (ADR-0016). Consumers emit events inside their own transaction; every matching subscription gets a payload built for its owner, delivered from the durable `jobs` queue with retries, and access is checked again before every attempt.

```go
keys := keyring.New(app)
j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(db)))
hooks := webhooks.New(app, db, j, keys, az.SubjectCan("tracker.task.view"))
hooks.OnDisabled(func(ctx context.Context, s webhooks.Subscription) {
    // tell s.Owner their endpoint was turned off (inbox, mail, ...)
})

// Managing subscriptions, in the tenant of ctx (your API decides who may):
sub, secret, err := hooks.Subscribe(ctx, webhooks.NewSubscription{
    URL: "https://ci.example.com/hooks", Owner: "app:ci", Events: []string{"task.*", "comment.created"},
})
// show secret once; receivers verify with it

// Inside the transaction that makes the change:
err = db.Tx(ctx, func(tx *sql.Tx) error {
    // ... the change, which gets history sequence seq ...
    return hooks.Emit(ctx, tx, webhooks.Event{Name: "task.updated", Scope: "project:" + p, Sequence: seq},
        func(ctx context.Context, owner string) (any, error) {
            return taskDTOFor(ctx, owner, id) // only what owner may see; nil sends nothing
        })
})
```

The module has no HTTP API of its own: expose subscriptions, the attempt log and redelivery through your API's DTOs.

## How it works

- **Subscriptions** belong to a tenant and have a URL, event filters (exact names, or prefixes ending in `*`; `*` is everything), an owner (an authz subject: `user:<id>` or `app:<id>`) and one secret, stored sealed with `keyring`. `RotateSecret` replaces it; attempts from then on are signed with the new one only. URLs must be `https` unless `allow_http` is set.
- **Emit** runs inside the caller's transaction. For each enabled subscription whose filter matches, it checks `Access(ctx, tx, owner, scope)`, calls the builder for the owner, and writes the delivery (the payload, stored) and a queue item in `tx`. A rolled-back change sends nothing. Owners without access, and owners the builder returns `nil` for, get nothing. **Emit reads through `tx` only:** the access check reads through the caller's transaction, so it sees that transaction's own changes. The builder must too: build the payload from values you already hold, or query through the `tx` in your closure, never through the pool. A pool query while your transaction holds a connection needs a second one, and with as many concurrent emitters as the pool has connections every one of them waits until its context ends. Revoked access is caught by the check on every attempt.
- **Payload** (`Content-Type: application/json`):
  `{"id": "msg_…", "type": "task.updated", "timestamp": "…", "sequence": 42, "data": {…}}`. The id is stable across retries and redeliveries. Deliveries aren't ordered: receivers must be idempotent (by id) and sort by `sequence` if order matters.
- **Signing** follows Standard Webhooks: headers `Webhook-Id`, `Webhook-Timestamp` (unix seconds) and `Webhook-Signature: v1,<base64 HMAC-SHA256 of "<id>.<timestamp>.<body>">`, keyed with the base64 part of the `whsec_…` secret. A receiver in Go checks one with [`signature.Verify`](signature/README.md), which doesn't need this module.
- **Every attempt** checks access again. If the owner lost access, or the subscription was disabled by hand or is gone, the attempt is logged as `dropped` (and logged at warn), and nothing is sent.
- **Delivery** runs on the `jobs` queue `webhooks.deliver`: a POST through the `httpclient` client `webhooks` with the SSRF guard on (private, loopback and link-local addresses refused after DNS resolution and on every redirect). A refused destination fails at once, with `destination address not allowed` in the attempt log (not the address it resolved to), and isn't retried. A 2xx is success; anything else, or no response, is retried with exponential backoff (30 s doubling to 2 h, with jitter) for `retry_for`.
- **Attempt log:** every attempt is a row (`Attempts`): delivery, attempt number, status (`succeeded`, `failed`, `dropped`), response code, latency, the first 1 KiB of the response and the error. `Redeliver(ctx, deliveryID)` sends a stored delivery again, with the same id and payload.
- **Auto-disable:** a subscription with no success for `disable_after` since its first failure is disabled (`DisabledReason: "failing"`); `OnDisabled` callbacks run once, with the tenant in ctx. A failure more than `retry_for` after the subscription's previous attempt starts a new failing spell instead: a quiet receiver that failed long ago isn't disabled by one more failure. Pending deliveries to a subscription disabled for failing, including the one whose failure disabled it, stay queued without being sent or logged, and go out if it is enabled within their `retry_for`. `Enable` turns it back on and forgets the failures; `Disable` turns it off by hand, which drops pending deliveries.
- **Tables** `tegel_webhook_subscriptions`, `tegel_webhook_deliveries` and `tegel_webhook_attempts` come from `webhooks.Migrations` (`migrations/V1__webhooks_init.sql`, with `jobs.Migrations` for the queue), which `tegel` copies into the service's `migrations/`; the module checks them at start. Every row carries `tenant_id`. Deliveries and attempts older than `retention` are deleted hourly (the jobs schedule `webhooks.prune`, or `Prune`). SQL runs on SQLite and Postgres.

## Configuration (`webhooks` section)

| Key | Default | |
|---|---|---|
| `disable_after` | `120h` (5 days) | no success for this long disables a subscription |
| `retry_for` | `24h` | how long a delivery is retried |
| `retention` | `720h` (30 days) | how long deliveries and attempts are kept |
| `allow_http` | `false` | accept `http://` URLs |
| `concurrency` | `4` | deliveries at once per instance |

The HTTP client is configured under `httpclient_webhooks` (timeout `10s`, no retries of its own, `block_private: true`). To deliver to an internal receiver, list it: `TEGEL_HTTPCLIENT_WEBHOOKS_ALLOW_PRIVATE=10.1.2.3,10.9.0.0/16`.

## Escape hatches

- `webhooks.WithClient(c)` replaces the HTTP client (you then own the SSRF guard).
- `webhooks.WithQueueOptions(...)` adds `jobs` queue options, such as `jobs.Backoff` or `jobs.PollInterval`.
- `Access` is any function `func(ctx, q authz.Querier, owner, scope string) (bool, error)`: `AuthzAccess(az, perm)` is the usual one, checking `perm` on the event's scope for the owner. `q` is the caller's transaction when emitting and the pool before attempts; read through it only (`az.In(q)`).

Errors: `ErrInvalid` (bad URL, filter or owner; an event without name, scope or builder), `ErrNotFound` (no such subscription or delivery in the tenant).
