@README.md

## Rules for changing the customers kit

- **Only what two kits need.** A deal, an invoice or a note belongs to its own kit (ADR-0024).
- **Tenants:** every table has `tenant_id TEXT NOT NULL`, every unique index starts with it, and every query filters by it. A new table goes into `TestTenantIsolation`, with a probe for each new way to read it.
- **SQL** must run on SQLite and Postgres: `$n` placeholders through `c.q()`, in argument order, each used once. Run the integration tests after SQL changes.
- **Search** uses LIKE on the `search` column, which `reindex` writes in lowercase: SQLite can't lowercase å, ä and ö itself. A new field that should be found goes into `reindex`.
- **Inside a transaction, use only `tx`.** SQLite has one writer, so a write through `c.db` there waits for itself.
- **API** types are named `customers…DTO`, unexported. Huma leaves out embedded structs whose name is unexported, so those (`WriteDTO`, `FilterParams`) are exported. Cover changes in `TestOverHTTP`.
- **After changing the API**, run `npm run api` in `web/`.
- **What a person reads is translated:** `refuse("customers.…")` with the text in `locales/*.yaml`, the Lingui macros in React, then `npm run texts`.
- **A new CSV column** goes into `places`, `known`, `fromRow` and `Export`; `TestExportComesBack` checks the round trip.
- **Schema changes** are new migrations (`V<next>__customers_<what>.sql`); never edit an applied one.
