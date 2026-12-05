# 0016 — webhooks: signed outgoing event delivery

**Status:** accepted · 2026-12-05

The tracker kit (ADR-0013) builds its integrations as normal apps that listen to webhooks. Most client services eventually want outgoing webhooks, and delivery that is reliable and signed is easy to get wrong in every copy.

## Decision

A new module, `modules/webhooks`.

- **Subscriptions** per tenant: URL, an event filter (names, with a trailing `*` wildcard), an owner (a user or an `app:<id>` install), enabled or disabled.
- **Secrets** are stored encrypted with `keyring`. Up to two secrets can be active at once, for rotation. Both signatures are sent until the old secret is retired.
- **The consumer emits** `webhooks.Emit(ctx, tx, event, payload, scope)`. This enqueues the deliveries inside the caller's transaction (`db.Tx` passes `tx`), so a rolled-back change sends nothing.
- **Payloads are filtered by permission.** Deliveries go only to subscriptions whose owner can read `scope` (`authz`). The consumer builds payloads containing only what that scope exposes. Field groups the owner can't see are left out.
- **Delivery** runs on the durable `jobs` queue (ADR-0018): a POST with a JSON body and the headers `Webhook-Id`, `Webhook-Timestamp` and `Webhook-Signature` (HMAC-SHA256, in the style of the Standard Webhooks spec). Retries back off exponentially for up to about 24 h. A 2xx response counts as success.
- **No ordering guarantee.** Payloads carry the consumer's sequence (the tracker's history sequence) and a stable id. Receivers must be idempotent and sort by sequence if order matters.
- **Delivery log** per subscription (status, latency, response code, a truncated body), with a manual redelivery. Retention is handled by the `jobs` queue.
- **Auto-disable** after 5 days (configurable) without a single success, with an event the consumer can surface to the user.
- **Outgoing requests** use `httpclient` with its new SSRF guard option. Private, loopback and link-local addresses are blocked by default, checked after DNS resolution, and config can allow them.
- Every table is tenant-aware and carries `tenant_id`; SQL is portable.

## Considered

- **Fire-and-forget POSTs from the request:** this loses events on failure, and a slow receiver slows the caller.
- **Delivering over `messaging`:** that fits fan-out inside the system. Webhooks need a separate delivery state, a log and retries for each subscription.
- **A delivery table owned by webhooks:** this works, but `mail` and other consumers would need the same retry machinery, so it goes into `jobs`.
- **The SSRF guard inside webhooks:** every outgoing request a user can influence needs it, so it belongs in `httpclient`.
