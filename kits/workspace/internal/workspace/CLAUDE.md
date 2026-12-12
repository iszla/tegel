@README.md

## Rules for changing the workspace kit

- **Only what two kits need.** Anything else belongs to the kit that needs it (ADR-0024).
- **Tenants:** every table has `tenant_id TEXT NOT NULL`, every unique index starts with it, and every query filters by it. A new table goes into `TestTenantIsolation`, with a probe for each new way to read it.
- **SQL** must run on SQLite and Postgres: `$n` placeholders through `w.q()`, in argument order, each used once. Run the integration tests after SQL changes.
- **API** handlers go through `Handle` and use the DTOs in `api.go`, named `workspace…DTO` (shown as `Workspace…DTO` in the API): all kits in a service share one set of schema names. Lists get `nullable:"false"` and are never nil.
- **After changing the API**, run `npm run api` in `web/`.
- **What a person reads is translated.** Server: `Refuse(kind, "workspace.…")` with the text in `locales/*.yaml`. React: the Lingui macros (`t`, `<Trans>`, ``msg`…` ``), then `npm run texts` in `web/` and fill in the `.po` files.
- **Schema changes** are new migrations (`V<next>__workspace_<what>.sql`); never edit an applied one.
