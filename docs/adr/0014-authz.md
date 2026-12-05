# 0014 — authz: scoped role-based access control

**Status:** accepted · 2026-12-05

`modules/auth` decides who is calling and guards routes by flat global roles (`auth.Roles("admin")`). The tracker kit (ADR-0013) needs to say "Anna is Developer on Backend and Viewer on Infra, and the Frontend team can edit Design". Any kit with shared workspaces will need the same.

## Decision

A new module, `modules/authz`, separate from `auth`. `auth` answers *who are you*; `authz` answers *what may you do where*. It has its own tables, which stay out of the `auth` package that every service imports.

- **Groups:** named sets of user ids, per tenant, managed by the kit or service. There is no sync from the identity provider in v1. The built-in group **`everyone`** contains every authenticated user of the tenant and is used for "public" resources.
- **Roles:** named sets of permissions, editable per tenant. Permissions are strings the consumer declares (`task.edit`, `project.manage`, `fieldgroup.finance.view`). authz never interprets them.
- **Grants:** (subject, role, scope).
  - The subject is `user:<id>`, `group:<id>` or `app:<id>` (an installed app's token).
  - The scope is an opaque resource string chosen by the consumer (`project:<id>`), or `*` for the whole tenant. A grant on `*` applies everywhere.
- **Checks:**
  - `authz.Can(ctx, perm, scope) (bool, error)` checks the `auth.Principal` in ctx.
  - `authz.Scopes(ctx, perm) (scopes []string, all bool, err error)` lets the consumer filter lists in SQL.
  - A Huma guard and a chi middleware **fail closed**: an error means 500, never "allowed".
- **Change events:** every change to a grant, role or group publishes `authz.changed` to `live` on `user:<id>` for each affected user. This lets per-connection caches refresh (ADR-0015). It is also written to `audit`, which gains a `tenant_id` so tenant admins can be shown their own audit log.
- **Bootstrap:** config names an `auth` role (for example `admin`). The first user with that role in a tenant becomes **Owner** on `*`, **only while the tenant has no Owner**. After that, admins are granted explicitly within each tenant, so a global `auth` role never makes someone Owner of every tenant.
- Every table is tenant-aware and carries `tenant_id` (ADR-0012). SQL is portable.
- Checks are cached per request. Decisions are not cached across requests, except by `live` connections, which refresh on `authz.changed`.

## Considered

- **Extending `auth`:** this would put database tables and group management into the module every service imports.
- **A policy engine** (OPA, Cedar, Zanzibar-style relation tuples): far more power than "role on scope" needs, and a new language for client developers.
- **Keeping it in the kit:** the next workspace kit would copy it, and access control is code that must be fixed everywhere at once (ADR-0012).
- **Mapping an `auth` role to `*` on every request:** `auth` roles are global, so one admin would own every tenant.
