# 0021 — Users from an OpenID provider

**Status:** accepted · 2026-12-12

The kits only worked with `auth/local`. With an OpenID provider, a service learns who someone is when they sign in, and nothing about anyone else. A tracker still has to show names next to old tasks and let people pick an assignee.

## Decision

- **`auth/oidc` records people as they sign in** (`WithUserStore(db)`, table `tegel_oidc_users`): ID, username, name, email and roles as of the latest sign-in. The provider stays the only place users are managed.
- **`auth.Directory`** is what code that shows or picks people depends on: look up by ID, search by name, and where to sign in. `auth/local` and `auth/oidc` both implement it, so a kit imports neither. In the CLI catalog they form the group `users`, and a service has one of them.
- **The browser asks the kit how to sign in** (`GET /api/<kit>/signin`, public): a URL to go to, or none for the username and password form. The same copied screens serve both.
- **Roles come from the provider's claim** and are used as they are. Roles missing at the latest sign-in are dropped from older sessions and API tokens.
- **Joining a tenant on first sign-in is opt-in, per tenant** (`authz.auto_join_tenants`). It is safe only when signing in already means being let in. It happens once, and a row remembers it, so removing a member isn't undone by their next request.

## Considered

- **Asking the provider for its users** (SCIM, admin APIs): every provider differs, many don't offer it, and it needs far more access than signing people in.
- **Creating local users on sign-in:** two records of the same person, with a password column that must never be used.
- **Joining every tenant automatically:** with an open provider (Google, say) anyone with an account would be a member.
- **An automatic redirect instead of a sign-in button:** a session cookie that doesn't stick would send the browser back and forth forever.

## Consequences

- People who have never signed in can't be assigned or mentioned yet.
- Removing someone at the provider takes effect here when their session ends. Back-channel logout would close that gap; it isn't built.
