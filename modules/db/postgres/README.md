# db/postgres

PostgreSQL through [pgx](https://github.com/jackc/pgx)'s `database/sql` driver, so the same `*db.DB`, sqlc code and migrations work as with SQLite.

```go
pg := postgres.New(app)   // TEGEL_DB_URL=postgres://app:secret@db:5432/app?sslmode=disable
```

- `url` is required; startup fails with an example if it's missing.
- The password in the URL is redacted by `config print`. In production prefer `TEGEL_DB_URL_FILE=/run/secrets/db_url`.
- Connecting retries until `connect_timeout`, and readiness reports the `db` check.
- For pgx-native features (COPY, LISTEN), get a raw connection: `conn, _ := pg.SQL().Conn(ctx)` then `conn.Raw(func(c any) error { pgxConn := c.(*stdlib.Conn).Conn(); ... })`.

## Configuration (section `db`, or `WithSection("other_db")`)

| Key | Default | Code option |
|---|---|---|
| `url` | (required) | `WithURL` |
| shared `connect_timeout`, `pool.*` | see [db](../README.md) | |
