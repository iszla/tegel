# authz

Tenant membership and scoped role-based access control: who may do what, where. `auth` says who the caller is; `authz` decides what they may do (ADR-0014).

```go
database := postgres.New(app)
tenants := tenant.New(app)
a := auth.New(app, sessions, tokens)
az := authz.New(app, database, authz.WithAudit(auditLog))
az.OnChange(func(ctx context.Context, tenant string, users []string) { streams.Invalidate(tenant, users) })

// Set up a tenant (ctx carries the tenant)
az.PutRole(ctx, authz.Role{ID: "developer", Name: "Developer", Permissions: []string{"task.view", "task.edit"}})
az.AddMember(ctx, "anna")
team, _ := az.CreateGroup(ctx, "Frontend team")
az.AddToGroup(ctx, team.ID, "anna")
az.Grant(ctx, "group:"+team.ID, "developer", "project:design")
az.Grant(ctx, authz.Everyone, "viewer", "project:handbook") // every member

// Check
ok, err := az.Can(r.Context(), "task.edit", "project:design")
scopes, all, err := az.Scopes(r.Context(), "task.view") // WHERE all OR project_id IN (…)
r.With(a.Require(), az.Require("task.edit", func(r *http.Request) string { return "project:" + chi.URLParam(r, "id") })).Post(…)

// Outside a request (webhooks, live streams, jobs)
az.For("acme", "app:github").Can(ctx, "task.view", "project:design")

// Inside a transaction: read through it, never the pool
err := database.Tx(ctx, func(tx *sql.Tx) error {
	ok, err := az.In(tx).Can(ctx, "task.edit", "project:design")             // the caller in ctx
	ok, err = az.In(tx).For("acme", "user:anna").Can(ctx, "task.view", scope) // anyone
	scopes, all, err := az.In(tx).Scopes(ctx, "task.view")
	…
})
```

## Model

- **Members:** a user has permissions in a tenant only if they are a member of it. Grants to non-members do nothing.
- **Groups:** named sets of members. `authz.Everyone` (`group:everyone`) is every member of the tenant; apps are never in it.
- **Roles:** named sets of permissions. Permissions are your own strings (`task.edit`); authz never interprets them. `authz.Owner` is built in and has every permission; it can't be edited or deleted.
- **Grants:** a role given to a subject (`user:<id>`, `group:<id>`, `app:<id>`, `authz.Everyone`) on a scope: your own resource string (`project:<id>`) or `authz.All` (`*`) for the whole tenant.
- **Subjects of callers:** a principal is `user:<Subject>`, unless `Principal.Attrs[authz.SubjectAttr]` says otherwise (issue app tokens with `"app:<id>"` there). A guest (`auth.NewGuest`) is `guest:<id>`: never a member, no grants, not even `Everyone`'s, and `Grant` refuses it.
- **Last owner:** an owner is a *member* with `owner` on `*`, granted directly, through a group or through `Everyone` (owner grants to non-members and apps don't count). A change that would leave a tenant that has an owner without one fails with `ErrLastOwner`: revoking that grant, removing that member, removing the last member from the owner group, or deleting that group. On Postgres concurrent removals are serialised, so two owners can't remove each other at once.
- **Removing a member** also removes their group memberships and direct grants. Deleting a role deletes its grants.

## Checks

- `Can`, `Scopes` and `Require` use the tenant and principal in ctx. Without a tenant they fail with `ErrNoTenant`; without a principal the answer is no.
- **Fail closed:** `Require` answers 500 on an error, 403 when denied. Put it after `auth`'s `Require`, so anonymous callers get 401.
- Grants are loaded once per request (one query) and kept for the request. `For` returns a `Checker` that loads once and keeps its answers: make a new one to see later changes, and use `OnChange` to know when.
- **Inside a transaction, check through it:** `az.In(tx)` has `Can`, `Scopes` and `For`, and reads through `tx` (any `authz.Querier`: `*sql.Tx`, `*db.DB`, sqlc's DBTX). `az.Can`, `az.Scopes` and `az.For(…)` read through the pool, so a check while your transaction is open needs a second connection while you hold one: with as many concurrent requests as the pool has connections (`db.pool.max_open_conns`, default 10), every one waits for a connection only they can free, until their context ends (on SQLite, also behind the transaction's write lock). The exception is a check already loaded earlier in the same request, before the transaction started. Checks through `In` see the transaction's own uncommitted writes, load on every `Can`/`Scopes` call (reuse a `Checker` from `In(tx).For` for many checks of one subject) and never bootstrap an owner (the request middleware does that before the handler).
- **OnChange** is called after every committed change with the users whose permissions may have changed, or `nil` for every user of the tenant (role changes, `Everyone` grants). Grants to apps call nothing.

## Zero-config behaviour

- Tables `tegel_authz_*`, on SQLite or Postgres and all keyed by tenant, come from `authz.Migrations` (`migrations/`), which `tegel` copies into the service's `migrations/`; the module checks them at start.
- Management methods take the tenant from ctx (`tenant.From`, which panics without one).
- No bootstrap: nobody owns a tenant until you grant it.
- **For other modules:** `az.SubjectCan("task.view")` is the access check that `webhooks.New` asks for.
- **Audit** (with `WithAudit`, which takes an `*audit.Log` or anything else with its `RecordChange`): every change is recorded as `authz.<what>` with the target subject, and as actor the subject of the principal in ctx (`user:<id>`, `app:<id>`), or `system` without one (commands, jobs). authz sets the actor itself, so `audit.WithActor` isn't needed for its events.
- **Command:** `app authz grant-owner <tenant> <user-id>` makes a user a member and owner of a tenant, for provisioning new tenants. It refuses an invalid tenant ID; with `authz.WithTenants(resolver)` (the `*tenant.Resolver` from `tenant.New`) it also refuses tenants the service isn't configured for and lists the ones it is.

## Config (`authz`)

| Key | Default | |
|---|---|---|
| `bootstrap_role` | (none; `WithBootstrapRole` sets a default) | an `auth` role, e.g. `admin`. The first user with it to use a tenant that has no owner becomes a member and owner there. Happens once per tenant, as the request starts (before the handler, so never inside its transaction); later admins are granted explicitly. |
| `bootstrap_tenants` | `[default]` | the tenants where the bootstrap may happen. The default is the single-mode tenant, so in `host` and `path` mode an admin of one tenant can't take over a new one by visiting it first. List a tenant here only until its owner exists; otherwise grant the first owner explicitly. |
| `auto_join_tenants` | `[]` | tenants every signed-in user joins as an ordinary member the first time they use them, with whatever `group:everyone` is granted there. For services where the sign-in itself decides who gets in, such as an OpenID provider that only lets chosen people use the app. Don't list a tenant when anyone can register. Happens once per user and tenant, so removing a member sticks. |
