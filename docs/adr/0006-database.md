# 0006 — pgx / modernc sqlite + sqlc, no ORM

**Status:** accepted · 2026-12-02

**Amended 2026-12-02 (implementation):** both drivers go through `database/sql` (pgx's `stdlib` driver for Postgres, modernc for SQLite). That way one `*db.DB` satisfies sqlc's `DBTX`, and `migrate` and future modules work with either engine. pgx-native features are still reachable via `conn.Raw`.

`modules/db` holds the shared interface, tx helper and health check. `db/postgres` uses pgx, and `db/sqlite` uses modernc (pure Go, no CGO). Queries are written in sqlc. Search uses LIKE, never FTS5.
