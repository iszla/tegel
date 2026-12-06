@README.md

## Rules for changing the tracker kit

- **Tenants:** every table has `tenant_id TEXT NOT NULL`, every unique index starts with it, and every query filters by it. A new table goes into `TestTenantIsolation`'s `tenanttest.Schema` list; a new way of reading data gets a probe there.
- **One lock per tenant:** every write to tasks, the closure table, counters or history goes through `t.tx`, which locks the tenant's `tracker_tenants` row. Don't write those tables outside it.
- **One connection per caller:** inside `t.tx`, read only through `tx`: `t.can(ctx, tx, …)`, `t.checks(tx)`, `t.visible(ctx, tx, …)`, never `t.db`, `t.az.Can`/`Scopes`, `People` or `List`. Don't query the pool (rendering markdown, `visible`, `People`) while rows are still open; read them into a slice and close them first. Otherwise as many concurrent callers as the pool has connections wait on each other until their deadline (`pool_test.go`).
- **Counters:** a change that moves tasks in or out of a subtree, or changes their project, category, estimate or archived state, must keep `tracker_rollups` right (`shiftRollups` for one task, `recomputeRollups`/`reconcileRollups` in bulk). `TestCountersStayConsistent` makes random edits and fails on any drift; add new operations to it.
- **Visibility:** read tasks through `visible` (hidden → `ErrNotFound`) and lists through `List`, which scopes by `authz.Scopes`. Never return a count, title or key from a project the caller can't view, except as `Progress.Hidden`.
- **SQL** must run on SQLite and Postgres: write `$n` placeholders through `t.q()`, in argument order, each used once (SQLite gets `?`); booleans as INTEGER 0/1 (`flag()`); `CAST($n AS BIGINT)` for parameters in a SELECT list; search with `LIKE` on `search_text` (lowercased markdown plain text, kept by `searchText` on every title or description write), never FTS. Build dynamic queries with `sqlBuilder`. Run `task test-integration MODULES=kits/tracker` after SQL changes.
- **Users aren't ours:** user ids are plain text, no foreign keys; names only through `People`.
- **API** handlers use the DTOs in `api.go`, never `Task` or `Project`, and go through `handle` (sign-in check, error mapping).
- **After changing the API**, regenerate the web client: `npm run api` in `web/`. The app uses the generated types through `web/src/tracker/api.ts`.
- **Schema changes** are new migrations (`migrations/V<next>__tracker_<what>.sql`); never edit an applied one.
