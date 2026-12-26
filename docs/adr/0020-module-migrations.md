# 0020 — module tables come from the service's migrations

**Status:** accepted · 2026-12-06

Modules with tables (audit, auth tokens, auth/local, totp, authz, session, jobs, live, inbox, webhooks) used to create and alter them at start. A service's database then held tables that appear nowhere in its `migrations/` folder or in git: they couldn't be reviewed, sqlc couldn't see them, and a module upgrade could change the schema without anyone noticing.

## Decision

- Each such module ships its SQL as `modules/<m>/migrations/V<n>__<prefix>_<what>.sql` (prefix = module path with `_`), embedded as `<pkg>.Migrations`. One portable SQL file per migration.
- Modules never create or alter tables. At start they call `db.CheckTables` and refuse to start, naming the missing table or columns and pointing at `tegel migrations`.
- The CLI copies them into the service: `tegel new` and `tegel add kit` after `go mod tidy`, and `tegel migrations` after an upgrade. It looks at the tegel modules the service builds (`go list -deps`), at the versions in `go.mod`, renumbers them after the service's own, and skips migrations the service already has (matched by the name after `V<n>__`).
- `V1` uses `CREATE … IF NOT EXISTS`, so databases that already have the tables adopt it. Databases from before v0.4 start once on v0.4.x first.
- Table-name options are removed (`WithTable`, `WithTokenTable`).
- `sqlite` and `postgres` require `migrate` in the catalog. `migrate` applies on start for every command, not only `serve`.
- Module tests and the kits apply the module migrations through `migrate.Merge`, so they run the SQL services get.
- **Amended 2026-12-26:** `tegel sync` and `tegel migrations` copy only for modules the service already has a migration of, as `tegel upgrade` does, and name the others. What a service builds is more than what it uses: krymp got the tables of authz and audit because it checks a webhook's signature, and aklat would have got tables it has under names of its own. `tegel migrations <module>` gets a module's first ones, and the table check at start names that command. `tegel new` and `tegel add kit` still copy for every module.

## Considered

- **Keep creating tables at start, document them.** Rejected: the tables still don't exist in the service's history.
- **Let `migrate` apply module migrations from the embedded FS directly.** No copy step, but the SQL is still invisible in the service and two histories (service and modules) would need ordering rules.

## Not covered

`messaging/sql`: Watermill creates one table per topic on first use (noted in its README).
