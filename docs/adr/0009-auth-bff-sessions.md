# 0009 — OIDC with the BFF pattern and server-side sessions

**Status:** accepted · 2026-12-02

`auth` provides the principal, RBAC middleware and Huma security schemes. `auth/oidc` validates bearer JWTs for API clients and runs the BFF login flow for SPAs, so tokens never reach the browser. This is the pattern the IETF browser-based-apps best-practice draft recommends. `session` stores sessions server-side (memory, SQL or Redis-compatible) with an opaque `__Host-` HttpOnly/Secure/SameSite=Lax cookie and CSRF protection on unsafe methods. `auth/local` comes in wave 2.

## Amendment · 2026-12-03

Shaped by porting an existing service to tegel:

- `auth` is a chain of authenticators (session, API tokens, bearer, Basic) instead of one mechanism. Present-but-invalid credentials are always `401`; routes pick roles, schemes and which challenges to send.
- Long-lived device and integration credentials are opaque, revocable API tokens (`auth.Tokens`), stored as SHA-256 hashes. These are not non-expiring JWTs.
- CSRF protection uses Go's `http.CrossOriginProtection` (Fetch Metadata + Origin) instead of synchronizer tokens. Every current browser sends those headers, and the SPA needs no token plumbing.
- `auth/local` (password users, first-run admin) moves ahead of Wave 2.
