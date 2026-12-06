# jobs

Scheduled jobs and on-demand background tasks, safe to run on several replicas.

```go
database := sqlite.New(app)
j := jobs.New(app, jobs.WithStore(jobs.NewSQLStore(database)))

j.Every("refresh-feeds", 15*time.Minute, feeds.Refresh)
j.Cron("nightly-report", "0 3 * * *", reports.Nightly)

scan := jobs.NewTask(j, "reindex", func(ctx context.Context, run *jobs.Run, a ScanArgs) error {
    run.Progress("scanning " + a.Path)
    return index.Rebuild(ctx, a.Path)
})

// in a handler: start it, or get 409 if it's already running
id, err := scan.Start(ctx, ScanArgs{Path: "/data"})
if errors.Is(err, jobs.ErrRunning) { ... }
status := scan.Status() // Running, RunID, Started, Finished, Error, Progress
```

## Durable queue

Work items that must survive restarts and be retried, such as webhook deliveries or mail (ADR-0018):

```go
j := jobs.New(app, jobs.WithTenant(tenant.Lookup, tenant.With)) // optional: items carry tenants
send := jobs.NewQueue(j, database, "mail.send", func(ctx context.Context, it jobs.Item[Mail]) error {
    err := smtp.Send(ctx, it.Args)
    if errors.Is(err, smtp.ErrNoMailbox) {
        return jobs.Permanent(err) // straight to dead, no retries
    }
    return err // nil: done; error: retried with backoff
}, jobs.Concurrency(8), jobs.MaxAttempts(12))

err := database.Tx(ctx, func(tx *sql.Tx) error {
    // ... the change itself ...
    _, err := send.Enqueue(ctx, tx, Mail{To: u.Email}, jobs.Key("welcome:"+u.ID), jobs.At(time.Now().Add(time.Hour)))
    return err
})
```

- **Transactional:** `Enqueue` writes the item inside the caller's transaction (`tx`; `nil` writes at once), so a rolled-back change enqueues nothing.
- **Storage:** table `tegel_job_items` on the `*db.DB` you pass (SQLite or Postgres), from `jobs.Migrations` (`migrations/V1__jobs_init.sql`, which also holds `tegel_job_leases` for `NewSQLStore`). `tegel` copies it into the service's `migrations/`; queues and the SQL store check their table at start. A queue always needs a database: there is no in-memory queue, because one that loses items on restart breaks the promise.
- **Replicas:** workers claim due items by setting a lock (`locked_until`, `locked_by`): `FOR UPDATE SKIP LOCKED` on Postgres, a single claim statement on SQLite. An item whose worker crashed is claimed again once its lock expires (the attempt timeout plus up to a minute); if the crashed attempt was its last, or the item is older than `MaxAge`, it is dead instead.
- **Retries:** exponential backoff with jitter (`Backoff`, default 10s doubling to 1h) until `MaxAttempts` (default 10) or `MaxAge` (default none), then the item is **dead**. A panic is a failed attempt. On shutdown, running items are cancelled and given back without counting the attempt.
- **Dedup:** `jobs.Key(k)` returns the waiting item with the same key in the same queue and tenant instead of adding one. A running item doesn't count, so a change made during a run gets its own run; if the running item then fails, the waiting one supersedes it.
- **Tenants:** with `WithTenant`, an item stores the tenant of the enqueuing ctx (`Item.Tenant`) and its handler runs with that tenant in ctx. jobs doesn't import the tenant module, so services without tenants are unaffected.
- **Retention:** done and dead items are deleted after `Retention` (default 7 days), checked every 10 minutes.
- **Workers** run only under `serve`, one dispatcher per queue polling every `PollInterval` (default 1s; an `Enqueue` on the same instance wakes it).
- **Dead items:** `q.RetryDead(ctx, ids...)` (no ids: all; of dead items sharing a key only the newest, and none whose key already has a waiting item), or `app jobs retry <queue> [id...]`. `q.Stats(ctx)` and `app jobs` show pending, done and dead counts.

Queue options: `Concurrency(n)` (default 4 per instance), `MaxAttempts(n)`, `MaxAge(d)`, `Backoff(min, max)`, `Timeout(d)` (per attempt, default 5m), `Retention(d)`, `PollInterval(d)`.

## Zero-config behaviour

- **Schedules:** `Every(d)` fires at multiples of `d` (every 15m: :00, :15, …), so all replicas agree on the slots. `Cron` takes standard 5-field expressions and descriptors such as `@daily`, in UTC unless prefixed with `CRON_TZ=Europe/Berlin`.
- **Replicas:** with a shared store (`NewSQLStore` on SQLite or Postgres), each schedule slot runs on exactly one replica, and a job or task never runs twice at once. Runs hold a lease (`lease_ttl`) renewed while they run, so a crashed replica's lock frees itself. A run that finds its lease taken over (after a long pause) is cancelled with `ErrLeaseLost` as its context's cause. The default `MemoryStore` only guards a single instance.
- **Overlap:** if a scheduled run is still going when its next slot comes, that slot is skipped with a warning. `Task.Start` returns `ErrRunning`.
- **Errors and panics** are logged with job name, run ID and duration, and kept in the status. Failed scheduled runs aren't retried; the next slot is the retry. A run skipped because its lease couldn't be taken (a store error) is logged and kept in the status the same way.
- **Shutdown:** stopping the app cancels the run contexts and waits for runs to return.
- **Commands:** schedules only run under `serve`. `app jobs` lists jobs; `app jobs run <name>` runs a scheduled job once in the foreground (handy for cron-driven or manual runs).
- **Management:** `GET /jobs` on the management port lists jobs with schedule, next run and last status.

## Configuration (`jobs` section)

| Key | Default | |
|---|---|---|
| `scheduler` | `true` | `false` stops schedules on this instance; tasks still run |
| `schedules.<name>` | | override a schedule: cron expression, `@every 5m`, or `off` |
| `lease_ttl` | `1m` | |
| `workers` | `true` | `false` stops queue workers on this instance; enqueueing still works |

`TEGEL_JOBS_SCHEDULES="nightly-report=0 4 * * *,refresh-feeds=off"` overrides from the environment. Unknown names fail startup.

## Escape hatches

- `jobs.WithStore(s)` takes any `Store` (Acquire/Release/DeleteExpired leases), e.g. Redis.
- `jobs.ScheduledAt(ctx)` gives a scheduled run its slot time, for idempotent processing ("report for the day before slot").
