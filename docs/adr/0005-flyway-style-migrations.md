# 0005 — Our own Flyway-style migrator

**Status:** accepted · 2026-12-02

goose and golang-migrate lack checksums and repeatable migrations. `modules/migrate` implements Flyway semantics: `V<ver>__desc.sql` and `R__desc.sql`, a `schema_history` table with checksums validated on startup, forward-only, `baseline`, out-of-order off by default, and a Postgres advisory lock or SQLite exclusive lock. Migrations come from an `embed.FS` and run on startup (can be turned off) or through `migrate` / `migrate info`. Go-code migrations come later.
