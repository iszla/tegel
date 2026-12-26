@README.md

## Rules for changing the blog kit

- **Tenants:** every table has `tenant_id TEXT NOT NULL`, every unique index starts with it, and every query filters by `tenant.From(ctx)`. A new table goes into `TestSchemaIsPerTenant`, and a new way of reading data gets a probe in `TestTenantsStayApart` (`tenanttest`).
- **Users aren't ours:** store user IDs as plain text, with no foreign key to the user table. Identity comes only through `Authors`.
- **Bodies:** never store or serve HTML from the browser. A new TipTap node or mark needs a case in `render.go` (escape everything) and a test in `render_test.go`, plus the extension in `web/src/blog/TextEditor.svelte`.
- **SQL** must run on SQLite and Postgres: `?` placeholders through `q()`, times as text in `timeFormat`, search with `LIKE` on `search_text` (lowercased in Go by `searchText`, since SQLite's `LOWER` folds ASCII only), never FTS.
- **API** handlers use the DTOs in `api.go`, never `Post` or `Image`. After changing them, regenerate the web client: `task web:api`.
- **Schema changes** are new migrations (`migrations/V<next>__blog_<what>.sql`); never edit an applied one.
