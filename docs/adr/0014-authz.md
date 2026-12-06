# 0014 — authz: tenant membership and scoped role-based access control

**Status:** accepted · 2026-12-05

**Amended 2026-12-06 (implementation):** `audit`'s `tenant_id` column is not added at start. Modules never create or alter tables (ADR-0020): the column comes from the audit migration, and the module only checks for it. No Huma guard was built; routes are guarded with the chi middleware `authz.Require`, and Huma handlers call `Can` themselves.

`modules/auth` decides who is calling and guards routes by flat global roles (`auth.Roles("admin")`). `auth.Principal` has no tenant, and `auth/local` users are global. The tracker kit (ADR-0013) needs to say "Anna is a member of tenant Acme, Developer on Backend and Viewer on Infra, and the Frontend team can edit Design". Any kit with shared workspaces will need the same.

## Decision

A new module, `modules/authz`, separate from `auth`. `auth` answers *who are you*; `authz` answers *which tenant do you belong to, and what may you do where*. It has its own tables, which stay out of the `auth` package that every service imports.

- **Membership:** (tenant, user id). A user who is not a member of the request's tenant has no permissions there, whatever their grants or their `auth` roles. Members are added by an Owner, by invitation (the kit's screen), or by bootstrap.
- **Groups:** named sets of member user ids, per tenant, managed by the kit or service. There is no sync from the identity provider in v1. The built-in group **`everyone`** means the tenant's members and is used for "public" resources. Apps are never in it.
- **Roles:** named sets of permissions, editable per tenant. Permissions are strings the consumer declares (`task.view`, `task.edit`, `project.manage`, `fieldgroup.finance.view`). authz never interprets them.
- **Grants:** (subject, role, scope).
  - The subject is `user:<id>`, `group:<id>` or `app:<id>` (an installed app's token).
  - The scope is an opaque resource string chosen by the consumer (`project:<id>`), or `*` for the whole tenant. A grant on `*` applies everywhere.
- **Checks:**
  - `authz.Can(ctx, perm, scope) (bool, error)` checks the `auth.Principal` in ctx.
  - `authz.Scopes(ctx, perm) (scopes []string, all bool, err error)` lets the consumer filter lists in SQL.
  - `authz.For(tenant, subject)` returns the same two checks for a subject without a request (webhook owners, live fan-out, apps, background work).
  - A Huma guard and a chi middleware **fail closed**: an error means 500, never "allowed".
- **Change hook:** `authz.OnChange(func(ctx, tenant, users []string))` is called after commit for every change to membership, a grant, a role or a group. A change to a role or to `everyone` reports "all users of the tenant" as one call, not one per user. The kit connects this hook to `live`, so neither module imports the other (ADR-0002). Every change is also written to `audit`.
- **Bootstrap:** config names an `auth` role (for example `admin`). The first user with that role in a tenant becomes a member and **Owner** on `*`, **only while the tenant has no Owner**. After that, admins are granted explicitly within each tenant, so a global `auth` role never makes someone Owner of every tenant.
- **Changes to existing modules:**
  - `auth` API tokens gain a `tenant_id` and are refused on any other tenant.
  - `audit` gains a `tenant_id`, taken from ctx and added to existing tables on start; it is empty for system events outside any tenant. Tenant admins are shown only their own tenant's events.
- Every table is tenant-aware and carries `tenant_id` (ADR-0012). SQL is portable.
- Checks are cached per request. Decisions are not cached across requests, except by `live` connections (ADR-0015).

## Considered

- **Extending `auth`:** this would put database tables, membership and group management into the module every service imports.
- **One user base per tenant**, with no membership table: host or path tenancy would then let any logged-in user into every tenant's public projects.
- **A policy engine** (OPA, Cedar, Zanzibar-style relation tuples): far more power than "role on scope" needs, and a new language for client developers.
- **Keeping it in the kit:** the next workspace kit would copy it, and access control is code that must be fixed everywhere at once (ADR-0012).
- **authz publishing to `live` itself:** `live` already uses `authz`, so the two modules would import each other.
