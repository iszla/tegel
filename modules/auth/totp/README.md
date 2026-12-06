# auth/totp

Authenticator-app codes (RFC 6238) as a second factor: Google Authenticator, Aegis, 1Password and similar apps. Secrets are sealed with [`keyring`](../../keyring) and recovery codes are stored hashed.

```go
keys := keyring.New(app)
second := totp.New(app, database, keys)

e, _ := second.Begin(ctx, user.ID, user.Username) // show e.QR() or e.Secret
codes, err := second.Confirm(ctx, user.ID, code)  // activates it; show the recovery codes once

res, err := second.Verify(ctx, user.ID, code)     // a TOTP code or a recovery code
```

- **Window:** codes from one 30-second step before or after now are accepted (`skew`).
- **Replay:** each step is accepted once, and never one older than the last accepted step. The step used to confirm can't be used to log in.
- **Enrolment:** the secret from `Begin` can be confirmed for `enrolment_timeout` (10 minutes); after that `Confirm` returns `ErrNotEnrolled` and the user starts again with `Begin`. Failed `Confirm` codes count against the same throttle as `Verify`.
- **Re-enrolment:** `Begin` on an enrolled user keeps the old secret working until `Confirm` replaces it.
- **Recovery codes:** they look like `k3x9-a7mz-q2bd-5ntw` (80 bits, so the stored SHA-256 hashes can't be searched even if the table leaks) and are accepted with or without dashes, in any case. Codes created before they had 80 bits (`k3x9a-7mzq2`, 50 bits) keep working; call `RegenerateRecoveryCodes` to replace them. `Verify` reports `Recovery` and `RecoveryLeft`, so the app can warn when few are left. `RegenerateRecoveryCodes` replaces them all.
- **Throttling:** after 5 failed codes per minute per user, `Verify` and `Confirm` return `ErrThrottled`, even for a correct code. It's a ratelimit instance named `totp`, configured under `ratelimit_totp`.
- **Lockout:** `lockout_after` (10) failed codes in a row lock the user out for `lockout` (1 minute); each further failure doubles it, up to `max_lockout` (24 hours). While locked, `Verify` returns `ErrThrottled`, even for a correct code or a recovery code. The count and lockout are stored in `tegel_totp`, so restarts and replicas don't reset them; a correct code resets both, as does `Disable`. `Failures(ctx, userID)` returns the count, so the app can alert the user (someone who knows their password is guessing codes) or end their sessions.
- `Disable` removes the secret and recovery codes, for a lost device or an admin reset.

SHA-1, 6 digits and a 30-second period are fixed: they're the only settings every authenticator app supports.

Tables `tegel_totp` and `tegel_totp_recovery`, on SQLite or Postgres, come from `totp.Migrations` (`migrations/V1__auth_totp_init.sql`, `V2__auth_totp_lockout.sql`, `V3__auth_totp_pending_expiry.sql`), which `tegel` copies into the service's `migrations/`; the module checks them at start.

## Config (`auth_totp`)

| Key | Default | |
|---|---|---|
| `issuer` | app name | label shown in the authenticator app |
| `skew` | `1` | steps accepted before/after now (0-2) |
| `recovery_codes` | `10` | codes created by `Confirm` / `RegenerateRecoveryCodes` |
| `lockout_after` | `10` | failed codes in a row before the first lockout |
| `lockout` | `1m` | first lockout; doubled for each further failure |
| `max_lockout` | `24h` | longest lockout |
| `enrolment_timeout` | `10m` | how long a secret from `Begin` can be confirmed |
