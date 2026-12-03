# db/sqlite

SQLite through [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite): pure Go, no CGO, cross-compiles anywhere.

```go
d := sqlite.New(app)     // data/app.db
migrate.New(app, d, migrations.FS)
```

Defaults are tuned for web services:
- `journal_mode=WAL`: readers don't block the writer.
- `synchronous=NORMAL`: safe with WAL.
- `busy_timeout=5s`.
- `foreign_keys=ON`.
- `_txlock=immediate`: write transactions take the lock up front, so concurrent writers queue up instead of failing with `SQLITE_BUSY`.

Parent directories of `path` are created on start. `:memory:` uses a single connection, because every connection to `:memory:` would otherwise be a separate database.

## Configuration (section `db`, or `WithSection("other_db")`)

| Key | Default | Code option |
|---|---|---|
| `path` | `data/app.db` | `WithPath` |
| `journal_mode` | `WAL` | |
| `synchronous` | `NORMAL` | |
| `busy_timeout` | `5s` | |
| `foreign_keys` | `true` | |
| `time_format` | driver default | how `time.Time` parameters are stored: `sqlite` (`2006-01-02 15:04:05.999999999-07:00`), `datetime` (`2006-01-02 15:04:05`) or `rfc3339` (`time.RFC3339Nano`, what the ncruces driver writes; use it when adopting a database written by ncruces). The default is modernc's `time.Time.String()` format. Reading back into `time.Time` works with all of them |
| shared `connect_timeout`, `pool.*` | see [db](../README.md) | |
