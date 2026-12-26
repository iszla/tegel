# audit

An append-only record of security-relevant events: logins and failures, credential changes, admin actions, token issuance.

```go
log := audit.New(app, database, audit.WithActor(func(ctx context.Context) string {
	if p, ok := auth.From(ctx); ok {
		return p.Subject
	}
	return ""
}))

log.Record(ctx, audit.Event{Action: "login.failed", Target: user.ID, Data: map[string]any{"reason": "totp"}})

page, _ := log.List(ctx, audit.Filter{Action: "login.", Subject: user.ID, Limit: 50})
next, _ := log.List(ctx, audit.Filter{Action: "login.", Subject: user.ID, Limit: 50, Before: page.Next})
```

- **Request details:** events recorded during a request get the client IP, user agent and request ID automatically. The IP honours `server.trusted_proxies`. `New` installs the middleware that does this. The user agent is cut to 512 bytes on a character boundary.
- **Stored text is valid UTF-8:** invalid bytes and NUL in any event field become U+FFFD, so a crafted header can't make the insert fail (Postgres rejects such text).
- **Actor:** filled by `WithActor` when the event doesn't set one. Use `"system"` for jobs.
- **Order:** `List` has the newest first, and events of the same millisecond in the order they were recorded. Between several instances of a service, the order within a millisecond is arbitrary.
- **Other modules** report changes through `RecordChange`, such as `authz.WithAudit(log)`, without importing audit.
- **Action:** a dotted name. A filter ending in `.` matches the prefix: `login.` matches `login.ok` and `login.failed`.
- **Tenant:** events recorded with a tenant in ctx (`modules/tenant`) carry it; events outside a tenant (jobs, startup) have none. `List` inside a tenant (a request with one in ctx) sees only that tenant's events; `Filter.Tenant` picks one explicitly, `AllTenants` lists every tenant's.
- **Subject:** matches events where a user is either the actor or the target ("everything about Anna").
- **Order and paging:** newest first, with cursor paging. IDs sort by time, so they double as cursors.
- **Data:** stored as JSON. **Never put secrets, passwords or tokens in it.**

Table `tegel_audit` comes from the module's migration (`migrations/V1__audit_init.sql`, embedded as `audit.Migrations`), which `tegel` copies into the service's `migrations/`; the module checks it at start and never creates or alters it. SQLite or Postgres. Databases from tegel v0.3 or older: start once on v0.4.x first, which adds `tenant_id`. Events older than the retention are deleted every `prune_interval`; `Prune` runs it on demand.

## Config (`audit`)

| Key | Default | |
|---|---|---|
| `retention` | `8760h` (365 days) | delete events older than this; `0s` keeps them forever |
| `prune_interval` | `1h` | how often old events are deleted |
