@README.md

## Rules for changing the crm kit

- **Tenants:** every table has `tenant_id TEXT NOT NULL`, every unique index starts with it, and every query filters by it. A new table goes into `TestCompaniesWithTheSameIDs` (its rows and a call to everything that reads or writes it).
- **SQL** must run on SQLite and Postgres: `$n` placeholders through `c.q()`, in argument order, each used once. Run the integration tests after SQL changes.
- **Inside a transaction, use only `tx`.** SQLite has one writer, so a write through `c.db` there waits for itself.
- **Every write** publishes on `Topic` for open screens and queues its webhook event in the same transaction. A new kind of change needs both, and a row in the README's event table.
- **A new event or action for automations** goes into `automations.go`, with its label in `locales/*.yaml`, its icon in `actions` in `web/src/crm/index.ts` and a case in `automate()` in the tests. Values at the event are read through `tx`; `Load` reads them again for texts.
- **Everything about a customer** must be in what `cust.Hold` registers: a new table with a `customer_id` goes into the export and the erasure.
- **Money** is whole öre (the currency's smallest unit) in an `int64`, never a float. Never add up different currencies.
- **Dates without a time** (due, closing) are `2026-12-31` strings in the company's time zone (`c.today()`); times are Unix milliseconds. Tests set the clock with `WithClock`.
- **API** types are named `crm…DTO`, unexported; never return a storage type. Huma leaves out embedded structs whose name is unexported, so those are exported. Cover changes in `TestOverHTTP`, then run `npm run api` in `web/`.
- **What a person reads is translated:** `workspace.Refuse` with the text in `locales/*.yaml`, the Lingui macros in React, then `npm run texts`.
- **A customer's page belongs to the customers kit.** Add to it with the slots in `web/src/crm/index.ts`.
- **Schema changes** are new migrations (`V<next>__crm_<what>.sql`); never edit an applied one.
- **Speed:** `BenchmarkCRM` has 50,000 customers. Lists and reports should stay under 100 ms.
- **Lists in a query string** need `query:"ids,explode"`: the generated client sends `ids=a&ids=b`, and without it Huma reads only the first.
