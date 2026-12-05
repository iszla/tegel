# 0018 — jobs: a durable queue with retries

**Status:** accepted · 2026-12-05

`jobs` runs schedules and single-instance tasks. Failed runs are not retried, and nothing is persisted per item. Webhook delivery (ADR-0016), and later the `mail` module, need work items that survive restarts and are retried with backoff. Building that inside each consumer would mean several copies of the hardest part. (The tracker's reconcile and period-start jobs are plain schedules and don't need the queue.)

## Decision

`jobs` gains a durable queue, alongside schedules and tasks.

- `q := jobs.NewQueue[Args](j, database, "webhooks.deliver", handler, opts...)` takes the `*db.DB` explicitly. The existing `Store` is a lease keyed by name, which may be Redis-backed, and doesn't fit items.
- `q.Enqueue(ctx, tx, args, jobs.At(t), jobs.Key(k))` writes the item (`tegel_job_items`) inside the caller's transaction, so it only exists if the change committed. An optional key deduplicates pending items.
- **Workers** claim items by updating `locked_until` and `locked_by`: `FOR UPDATE SKIP LOCKED` on Postgres, and a single claim transaction on SQLite. A crashed worker's items become claimable again when the lock expires. Concurrency is set per queue.
- **Retries:** exponential backoff with jitter, a maximum number of attempts or maximum age per queue, then a **dead** state. The handler can return `jobs.Permanent(err)` to go straight to dead. A command retries dead items.
- **Retention:** finished and dead items are deleted after a configurable time per queue.
- **Tenants:** items carry an optional `tenant_id`, copied from ctx when there is one. The handler runs with that tenant in ctx. `jobs` reads the tenant through a small hook, not by importing `tenant`, so services without tenants keep working.
- **Store:** SQL only. The `MemoryStore` refuses queues, because a queue that loses items on restart breaks the promise.
- An inspection endpoint on the management port is deferred.

## Considered

- **A queue table per consumer:** several copies of leasing, backoff and retention.
- **Watermill or `messaging` as the queue:** no per-item state to inspect, no delayed delivery that works on both SQLite and Postgres, and the SQL outbox is Postgres-only.
- **An external queue (River, asynq):** Postgres- or Redis-only, but tegel supports SQLite.
