# migrate

Flyway-style SQL migrations from an `fs.FS` (usually `embed.FS`), for PostgreSQL and SQLite.

```go
//go:embed migrations/*.sql
var migrations embed.FS

d := postgres.New(app)
migrate.New(app, d, migrations)   // applied on start, before the servers accept traffic
```

Construct it right after the database: modules that have tables (audit, auth/local, authz, …) only check their schema at start, so their migrations must be applied by then. Their SQL is in the service's `migrations/` folder, copied by `tegel sync` (see "Module migrations").

## Files

| Name | Meaning |
|---|---|
| `V1__create_todo.sql` | versioned: applied once, in numeric version order (`V1.1`/`V1_1` < `V1_2` < `V1_10` < `V2`) |
| `R__open_todos_view.sql` | repeatable: applied after the versioned ones, and again whenever its content changes |

Subdirectories are scanned too. A `.sql` file with any other name fails startup, which catches typos like `v1_init.sql`.

## Guarantees

- Each migration runs in its own transaction together with its history row. A failing migration is rolled back completely and not recorded.
- The history table (`schema_history`) stores checksums, which are validated on every run:
  - Editing an applied migration fails startup. Add a new migration instead.
  - CRLF/LF and BOM differences don't count as edits.
  - A migration that was applied but is missing locally fails startup.
  - A new version older than the latest applied one fails unless `out_of_order: true`.
- Forward-only: there are no down migrations.
- Concurrent migrators apply each migration exactly once: on PostgreSQL an advisory lock serializes them; on SQLite each migration reads the history, plans and applies inside one write (IMMEDIATE) transaction, so a second process sharing the file sees what the first applied.
- Not supported yet: statements that can't run in a transaction, such as `CREATE INDEX CONCURRENTLY`.

## Commands

```
app migrate                    apply pending migrations (works with on_start: false)
app migrate info               table of every migration and its state
app migrate validate           check checksums and order without applying
app migrate baseline [version] adopt an existing database: record a baseline, skip older migrations
```

`info`, `validate` and `baseline` never apply migrations, even with `on_start: true`. The `migrate` commands start only the hooks up to and including migrate's own (the database and whatever comes before it), so modules constructed after it don't check for tables that are about to be created.

## Module migrations

Modules with tables ship their SQL as `migrations/V<n>__<module>_<what>.sql`, embedded as `<pkg>.Migrations`. `tegel new`, `tegel add` and `tegel sync` copy the ones a service doesn't have yet into its `migrations/`, numbered after the service's own, so every table is in the service's history and reviewable in git; `tegel sync` does so for modules the service has some of already, and `tegel migrations <module>` for a new one. A module refuses to start when its tables or columns are missing.

Tests and runnable examples can apply module migrations directly:

```go
fsys, err := migrate.Merge(local.Migrations, audit.Migrations, migrations.FS) // renumbered V1, V2, … in this order
migrate.New(app, d, fsys)
```

Adding a source in the middle renumbers everything after it, so don't use `Merge` for a database you keep.

## Adopting an existing database

For an app that created its schema without migrations (`CREATE TABLE IF NOT EXISTS` at startup, hand-written `ALTER`s):

1. Dump the current schema (`sqlite3 app.db .schema`, `pg_dump --schema-only`) and turn it into `V1__baseline.sql`, so new installs get the same schema.
2. Put later changes in `V2__…` and up as usual.
3. On every existing database, run `app migrate baseline 1` once (or set `baseline_version: 1` so it happens on the first start; empty databases still get V1). This records V1 as applied without running it; V2+ then apply normally.
4. Remove the old startup schema code in the same release.

If old installs might be at different schema versions, make `V2+` tolerant (`ADD COLUMN IF NOT EXISTS` on Postgres) or baseline each install at the version that matches it.

## Configuration (`migrate` section)

| Key | Default | Code option |
|---|---|---|
| `on_start` | `true` | `WithOnStart`. Applies pending migrations at start, for serving and for every command that starts hooks (`users create`, …), except `migrate`'s own |
| `table` | `schema_history` | `WithTable` |
| `out_of_order` | `false` | |
| `baseline_version` | | when set, the history is empty and the database already has tables, baseline first. A new, empty database gets every migration, so one config serves old and new installs |
