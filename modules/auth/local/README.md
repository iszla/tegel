# auth/local

Users with passwords in the app's own database: HTTP Basic, session login, first-run setup and a `users` command.

```go
database := sqlite.New(app)
sm := session.New(app)
users := local.New(app, database, local.WithSessionRoutes()) // POST /auth/login, /auth/logout
a := auth.New(app, auth.Session(sm), users.Basic("dav"), tokens)
a.CheckSubjects(users.Active) // disabled or deleted: their sessions and tokens stop working

// first-run setup endpoint (the app decides who may call it)
user, err := users.Setup(ctx, local.NewUser{Username: in.Username, Password: in.Password})
if errors.Is(err, local.ErrSetupDone) { /* 409 */ }
```

## Zero-config behaviour

- **Tables:** `tegel_users` (plus `tegel_users_setup`, always empty), on SQLite or Postgres, from `local.Migrations` (`migrations/V1__auth_local_init.sql`). `tegel` copies them into the service's `migrations/`; the module checks them at start and never creates them.
- **Usernames** are case-insensitive (stored lowercase): 1–64 characters out of `a-z 0-9 . _ @ -`. User IDs are opaque (`usr_…`) and become `Principal.Subject`. Roles are stored with the user.
- **Passwords:** at least `min_password_length` (8) characters, hashed with argon2id (19 MiB, 2 passes). bcrypt hashes can be imported with `SetPasswordHash` and are upgraded to argon2id at the next login.
- **Verification** gives the same `auth.ErrInvalidCredentials` for an unknown user, a wrong password, a disabled user and a throttled username. Unknown users are checked against a dummy hash and disabled users against their own, so timing doesn't reveal which usernames exist.
- **Disabling and deleting:** `Verify` refuses a disabled user at once. Sessions and API tokens issued earlier stop working only through `users.Active`, wired with `a.CheckSubjects(users.Active)`: it refuses `usr_…` subjects that are disabled or gone and lets every other subject through (OIDC, service tokens). It also drops roles the user has lost since the session or token was issued, so `SetRoles` demotions take effect on the next request; added roles need a new login or token.
- **Password changes** don't end sessions or revoke tokens by themselves: after `SetPassword`, call `sm.DestroyOwner(ctx, user.ID, current)` and `tokens.RevokeAll(ctx, user.ID)`. With `WithSessions(sm)`, `app users passwd` ends the user's sessions; it runs in its own process, so that needs a shared store such as `session.NewSQLStore`.
- **Brute force:** failed logins are limited per username and client IP via `ratelimit_login` (10 per minute, refilled evenly), and per username across all clients via `ratelimit_login_user` (100 per minute). A successful login resets the per-client counter. One client guessing a known username can't lock its owner out from elsewhere; only a spread-out attack past the per-username ceiling does, and the owner then gets the same `wrong username or password` (the throttle is logged at WARN). Behind a proxy, set `server.trusted_proxies` so the client IP is right. Add `ratelimit` middleware `ByIP` on the login route to also limit attempts across usernames.
- **Hashing is bounded:** at most `hash_concurrency` password checks run at once (GOMAXPROCS by default), so a flood of logins or Basic headers with random usernames can't allocate 19 MiB per request. The rest wait for a slot; one whose request context ends first gets 503.
- **Basic auth cost:** successful checks are cached in memory for `cache_ttl` (5 min), keyed by a hash of username and password. Changing the password, roles or disabled flag drops the cache entry. WebDAV clients and scripts that send Basic on every request don't pay argon2 each time.
- **Setup:** `Setup` creates the first user with `setup_roles` (`admin`) and fails with `ErrSetupDone` once any user exists, even under concurrent calls. Any other failure, such as a missing INSERT privilege on `tegel_users_setup`, is returned as an error. `bootstrap.username` and `bootstrap.password` do the same at start, for unattended deploys, giving the user exactly `bootstrap.roles` (`setup_roles` are not added): bootstrap is skipped (logged at INFO) when users exist, and any other error fails start.
- **Login routes** (`WithSessionRoutes`): `POST login_path` accepts JSON or a form with `username` and `password`. It answers `Me` JSON and sets the session cookie, or a 401 problem. `POST logout_path` answers 204.
- **Command:** `app users list`, `app users create <name> [--role admin]`, `app users passwd <name>`. The password is read from stdin.

## Configuration (`auth_local` section)

| Key | Default |
|---|---|
| `min_password_length` | `8` |
| `bootstrap.username` / `bootstrap.password` | (none) |
| `bootstrap.roles` | `[admin]`: roles of the bootstrap user, used as given |
| `setup_roles` | `[admin]` |
| `login_path` / `logout_path` | `/auth/login` / `/auth/logout` |
| `cache_ttl` | `5m` (`0` disables) |
| `hash_concurrency` | `0` (GOMAXPROCS): password checks running at once; others wait until their request ends, then get 503 |

Use `TEGEL_AUTH_LOCAL_BOOTSTRAP_PASSWORD_FILE` for the bootstrap password in production.

## Escape hatches

- `users.Verify(ctx, username, password)` for your own login flows, e.g. issuing API tokens to devices: `Verify`, then `tokens.Issue`. Pass `local.WithClient(ctx, ratelimit.ByIP(r))` so failures are throttled per client; without it all callers share one bucket per username.
- `HashPassword` / `CheckPassword` on their own.
-  for another table name.
