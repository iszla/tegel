# 0011 — an OIDC server is the first service built on tegel

**Status:** accepted · 2026-12-03

The first service built on tegel is a small OpenID Connect provider. We chose it because it has a hard, testable specification (the OpenID conformance suite) and uses most of tegel: auth/local, session, ratelimit, jobs, storage, migrate, openapi, spa.

Decisions that affect tegel:

- **The service is a separate repo**, created with `tegel new`. It pins a real tegel release train, so a train is cut first. During development a local `go.work` points at the tegel checkout.
- **The OIDC provider stays in the service**, because it has one user. Generic pieces it needs become tegel modules:
  - `modules/ssr`: server-rendered `html/template` pages. Strict per-request nonce CSP, cross-origin CSRF protection plus a form token for older browsers, form decoding with field errors, flash messages, content-hashed static assets, and template reload from disk in development. No component framework and no JavaScript pipeline. The name avoids confusion with `spa`.
  - `modules/audit`: append-only audit log with retention handled by `jobs`.
  - `modules/auth/totp`: TOTP enrolment, verification (±1 step), replay protection and recovery codes.
  - `modules/keyring`: encryption at rest under a master key from config (`_FILE`), using AES-256-GCM with key IDs so keys can rotate. Used for TOTP secrets and the provider's signing keys.
- **Signing algorithms:** ES256 by default, RS256 and ML-DSA-65 (FIPS 204) opt-in per client. ML-DSA is future-proofing; making it the default would break relying parties that don't know it.
- The protocol core is **zitadel/oidc v3 `op`** (OpenID Certified), with storage, login, access rules and claims written by us. A spike confirms first that it allows our choices: opaque access tokens, ES256 by default with RS256 per client, and refresh-token reuse detection. If it fights us, we write the protocol on go-jose instead.
