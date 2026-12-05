# 0018 — jobs: a durable queue with retries

**Status:** accepted · 2026-12-05

`jobs` runs schedules and single-instance tasks. Failed runs are not retried, and nothing is persisted per item. Webhook delivery (ADR-0016), the tracker's daily snapshots (ADR-0013), and the future `mail` module all need work items that survive restarts, are retried with backoff, and can be inspected. Building that inside each consumer would mean three copies of the hardest part.

## Decision

`jobs` gains a durable queue, alongside schedules and tasks.

- `q := jobs.NewQueue[Args](j, "webhooks.deliver", handler, opts...)`
- `q.Enqueue(ctx, tx, args, jobs.At(t), jobs.Key(k))` writes the item inside the caller's transaction, so it only exists if the change committed. An optional key deduplicates pending items.
- **Workers** claim items with a lease (as runs do today), `FOR UPDATE SKIP LOCKED` on Postgres, and a single claiming worker on SQLite. Concurrency is set per queue.
- **Retries:** exponential backoff with jitter, a maximum number of attempts or maximum age per queue, then a **dead** state. The handler can return `jobs.Permanent(err)` to go straight to dead.
- **Retention:** finished and dead items are deleted after a configurable time per queue. The delivery log for webhooks reads from these items.
- **Inspection:** `GET /jobs/queues` on the management port shows depth, oldest item, and counts of failed and dead items. A command retries dead items.
- **Store:** SQL only (`NewSQLStore`). The `MemoryStore` refuses queues, because a queue that loses items on restart breaks the promise.
- Tenant-aware: items carry `tenant_id` and run with the tenant in ctx.

## Considered

- **A queue table per consumer:** three copies of leasing, backoff and retention.
- **Watermill or `messaging` as the queue:** it has retries, but no per-item state to inspect, no delayed delivery that works on both SQLite and Postgres, and no transactional enqueue on every backend.
- **An external queue (River, asynq):** Postgres- or Redis-only, but tegel supports SQLite.
