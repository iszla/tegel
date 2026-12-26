# portal

A backend service built from [tegel](https://github.com/iszla/tegel) modules. See `STATUS.md` for current work.

## Commands

- `task run` / `task dev` — run, or live reload (plus `task web:dev` for the frontend)
- `task test` — tests; `task lint`; `task ci` — everything CI runs
- `task verify` — build as a clean clone does (no `go.work`, no local `replace`); the pre-push hook (`task hooks`) runs it, so run it before committing work that depends on tegel changes
- `task sqlc` — regenerate `internal/store` from `queries/*.sql`
- `go run . migrate info` — migration status
- `task web:api` — regenerate the typed frontend client after changing handlers
- `task web:test` — the frontend's tests; `npm run check` in `web/` checks types, where warnings count as errors
- `go run . config print` — effective config and where each value came from

## Rules

- **TDD.** Write a failing test first. `main_test.go` shows how to start the whole service in-process with `tegeltest`.
- **Explicit wiring** in `wire()` in `main.go`. Constructors take `app` plus typed dependencies. Construction order = start order. No globals, no `init()`.
- **Config** comes from `config.yaml` and env vars `TEGEL_<SECTION>_<KEY>`. Secrets use `_FILE`. Never commit secrets.
- **API uses DTOs only.** Never return database rows from handlers.
- **Migrations** are forward-only: `migrations/V<n>__description.sql`. Never edit an applied migration.
- **Search uses LIKE**, not SQLite FTS5.
- **Frontend:** Svelte 5 in `web/src`. Build on the components in `web/src/tegel/ui` ([what there is](https://github.com/iszla/tegel/blob/main/modules/ui/README.md)). Never edit them: `tegel sync` replaces them.
- **The look** is in `web/src/theme.css`. A component's own `<style>` uses the theme's variables (`--surface`, `--muted`, `--accent-text`), never fixed colours.
- **Pages** are listed in `web/src/routes.ts`. Links are plain `<a href>`.
- Upgrade tegel modules together (Renovate groups them as one release train).
