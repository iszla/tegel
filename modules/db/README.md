# db

What every SQL database module shares. You normally use a driver module, [`db/postgres`](postgres/) or [`db/sqlite`](sqlite/), and get a `*db.DB` back:
- it implements sqlc's `DBTX` (database/sql flavor), so `store.New(d)` works in constructors
- it connects when the app starts
- `d.Tx(ctx, fn)` runs `fn` in a transaction: commit on nil, rollback on error or panic
- `d.SQL()` is the underlying `*sql.DB`; it panics with a clear message if used before start
- `d.Dialect()` is `db.Postgres` or `db.SQLite`, and `Dialect.Placeholder(n)` gives `$n` or `?`

On start, the driver opens the pool and pings, retrying with backoff until `connect_timeout` (so a database container starting alongside the app is fine). It also adds a readiness check named after the section, and closes the pool on stop.

## sqlc

Generate for `database/sql`, so the same code works with both drivers:

```yaml
# sqlc.yaml
version: "2"
sql:
  - engine: postgresql        # or sqlite
    queries: queries/
    schema: migrations/
    gen:
      go: { package: store, out: internal/store, sql_package: database/sql }
```

## Module schemas

Modules never create tables. Their SQL ships as migrations that the service applies (see `modules/migrate`), and at start they call `d.CheckTables(ctx, "audit", map[string][]string{"tegel_audit": {"id", "action", …}})`. A missing table or column fails start with a message saying which migrations to add.

## Shared configuration (inside the driver's section, default `db`)

| Key | Default |
|---|---|
| `connect_timeout` | `30s` |
| `pool.max_open_conns` | `10` |
| `pool.max_idle_conns` | `5` |
| `pool.conn_max_lifetime` | `30m` |
| `pool.conn_max_idle_time` | `5m` |

Writing a new driver module: embed `db.Config` in your config struct (it's flattened into your section) and call `db.Register(app, section, dialect, cfg.Config, open)`.
