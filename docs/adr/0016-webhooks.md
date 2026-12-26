# 0016 — webhooks: signed outgoing event delivery

**Status:** accepted · 2026-12-05

The tracker kit (ADR-0013) builds its integrations as normal apps that listen to webhooks. Most client services eventually want outgoing webhooks, and delivery that is reliable and signed is easy to get wrong in every copy.

## Decision

A new module, `modules/webhooks`.

- **Subscriptions** per tenant: URL, an event filter (names, with a trailing `*` wildcard), an owner (a user or an `app:<id>` install), enabled or disabled.
- **Secrets** are stored encrypted with `keyring`. Rotating a secret replaces it; there is only one active secret per subscription in v1.
- **The consumer emits** `webhooks.Emit(ctx, tx, event, scope, build)`. This enqueues one delivery per matching subscription inside the caller's transaction (`db.Tx` passes `tx`), so a rolled-back change sends nothing.
- **Payloads are built per subscription.** `build(ctx, owner)` receives `authz.For(tenant, owner)` and returns the payload that owner may see. Field groups the owner can't see are left out. Subscriptions whose owner can't read `scope` get nothing.
- **Permission is checked again at every attempt.** A retry or a manual redelivery after the owner lost access is dropped and logged, not sent.
- **Delivery** runs on the durable `jobs` queue (ADR-0018): a POST with a JSON body and the headers `Webhook-Id`, `Webhook-Timestamp` and `Webhook-Signature` (HMAC-SHA256, in the style of the Standard Webhooks spec). Retries back off exponentially for up to about 24 h. A 2xx response counts as success.
- **No ordering guarantee.** Payloads carry the consumer's sequence (the tracker's history sequence) and a stable id. Receivers must be idempotent and sort by sequence if order matters.
- **Delivery log:** the module's own attempts table (subscription, delivery id, attempt, status, latency, response code, a truncated body), with a manual redelivery. Rows are deleted after 30 days by a schedule.
- **Auto-disable** after 5 days (configurable) without a single success, with an event the consumer can surface to the user.
- **Outgoing requests** use `httpclient` with its new SSRF guard option. Private, loopback and link-local addresses are blocked by default, checked after DNS resolution and again on every redirect. Config can allow them.
- Every table is tenant-aware and carries `tenant_id`; SQL is portable.
- **Amended 2026-12-26: a receiver doesn't need the module.** krymp only checks signatures, and got the job queue, the keyring, authz and audit with it. Signing is now a module of its own, `modules/webhooks/signature`, that imports nothing of tegel. webhooks doesn't import authz any more: `Access` reads through `db.Querier`, and `az.SubjectCan(perm)` makes one. authz in turn takes any `Recorder` for its changes instead of importing audit.

## Considered

- **Fire-and-forget POSTs from the request:** this loses events on failure, and a slow receiver slows the caller.
- **Delivering over `messaging`:** that fits fan-out inside the system. Webhooks need a separate delivery state, a log and retries for each subscription.
- **A delivery table owned by webhooks:** this works, but `mail` and other consumers would need the same retry machinery, so it goes into `jobs`.
- **The SSRF guard inside webhooks:** every outgoing request a user can influence needs it, so it belongs in `httpclient`.
- **Two active secrets for overlap during rotation:** useful, but deferred until someone asks for it.

## Amendment 2026-12-06: auto-disable needs recent evidence

The failing spell started at the first failure and ended only with a success. A low-traffic receiver that failed once, then had no events for days, was disabled by the next single failure, and that delivery was given up as permanent.

- **A quiet gap starts a new spell.** If the subscription's previous attempt (from the attempt log, not counting `dropped`) is older than `retry_for`, a failure resets `failing_since` to now. Between retries the gap is at most the backoff cap (2 h), so a receiver that stays down is still disabled after `disable_after`. No migration was needed. If `retention` is set shorter than `retry_for`, pruned attempts look like a quiet gap.
- **The disabling delivery isn't dropped.** Deliveries to a subscription disabled for failing, including the one whose failure disabled it, stay on the `jobs` queue and are retried with backoff without being sent or logged. If the subscription is enabled within their `retry_for`, they go out; otherwise they die at `MaxAge` like any other delivery. A subscription disabled by hand still drops pending deliveries, and `Redeliver` remains for older ones.
