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

## Zero-config behaviour

- **Schedules:** `Every(d)` fires at multiples of `d` (every 15m: :00, :15, …), so all replicas agree on the slots. `Cron` takes standard 5-field expressions and descriptors such as `@daily`, in UTC unless prefixed with `CRON_TZ=Europe/Berlin`.
- **Replicas:** with a shared store (`NewSQLStore` on SQLite or Postgres), each schedule slot runs on exactly one replica, and a job or task never runs twice at once. Runs hold a lease (`lease_ttl`) renewed while they run, so a crashed replica's lock frees itself. The default `MemoryStore` only guards a single instance.
- **Overlap:** if a scheduled run is still going when its next slot comes, that slot is skipped with a warning. `Task.Start` returns `ErrRunning`.
- **Errors and panics** are logged with job name, run ID and duration, and kept in the status. Failed scheduled runs aren't retried; the next slot is the retry.
- **Shutdown:** stopping the app cancels the run contexts and waits for runs to return.
- **Commands:** schedules only run under `serve`. `app jobs` lists jobs; `app jobs run <name>` runs a scheduled job once in the foreground (handy for cron-driven or manual runs).
- **Management:** `GET /jobs` on the management port lists jobs with schedule, next run and last status.

## Configuration (`jobs` section)

| Key | Default | |
|---|---|---|
| `scheduler` | `true` | `false` stops schedules on this instance; tasks still run |
| `schedules.<name>` | | override a schedule: cron expression, `@every 5m`, or `off` |
| `lease_ttl` | `1m` | |

`TEGEL_JOBS_SCHEDULES="nightly-report=0 4 * * *,refresh-feeds=off"` overrides from the environment. Unknown names fail startup.

## Escape hatches

- `jobs.WithStore(s)` takes any `Store` (Acquire/Release/DeleteExpired leases), e.g. Redis.
- `jobs.ScheduledAt(ctx)` gives a scheduled run its slot time, for idempotent processing ("report for the day before slot").
