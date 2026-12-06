# session

Server-side sessions with an opaque cookie, plus CSRF protection.

```go
db := postgres.New(app)
session.New(app, session.WithStore(session.NewSQLStore(db)))

// in a handler (plain chi or Huma: both get the request context)
s := session.From(ctx)
s.Renew()                         // on login: new token, same values
_ = s.Set("user_id", user.ID)
id, ok := session.Get[int64](s, "user_id")
s.Destroy()                       // on logout
```

## Zero-config defaults

- The cookie is `__Host-session`: `HttpOnly`, `Secure`, `SameSite=Lax`, `Path=/`, no domain. The value is 32 random bytes. The store only ever sees its SHA-256 hash, so a leaked session table can't be used to hijack sessions.
- Sessions are loaded on first use and saved just before the response headers go out. Make changes before writing the response; later changes are logged and lost.
- Nothing is written, and no cookie is set, until a handler stores a value. Static assets and anonymous requests cost nothing.
- Sessions expire after 7 days without use (`idle_timeout`) and 30 days after creation (`max_lifetime`), whichever comes first. Reads slide the idle expiry forward, but at most once a minute, so read-heavy traffic doesn't write on every request.
- `From` outside the middleware (no `session.New`) returns a detached session that is never saved; `Detached()` reports it.
- `s.ExpireWithin(d)` shortens the expiry of this request's save to `d`, for short-lived anonymous state such as a login in progress. Any later request that uses the session gives it the usual expiry again.
- Values are stored as JSON. `Get[T]` decodes into any type.
- Store: in memory (`NewMemoryStore`). It is lost on restart and not shared between replicas. Use `NewSQLStore(db)` for SQLite or Postgres. Its table `tegel_sessions` comes from `session.Migrations` (`migrations/V1__session_init.sql`), which `tegel` copies into the service's `migrations/`; the store checks it at start. Expired sessions are deleted every 10 minutes.
- **CSRF:** unsafe requests (POST, PUT, PATCH, DELETE) from another origin are rejected with a `403` problem. This uses Go's `http.CrossOriginProtection`, which checks the `Sec-Fetch-Site` and `Origin` headers that every current browser sends. No tokens to thread through forms or the SPA. Requests without those headers (curl, server-to-server) pass, since they don't carry a victim's cookies.

## Configuration (`session` section)

| Key | Default | Code option |
|---|---|---|
| `cookie.name` | `__Host-session` | `WithCookieName` |
| `cookie.secure` | `true` | |
| `cookie.same_site` | `lax` | `strict` or `none` (`none` requires `secure`). `strict` breaks logins that return through a redirect from another site, such as `auth/oidc` with an external provider |
| `cookie.persistent` | `true` | `false`: a browser-session cookie without `Max-Age` |
| `idle_timeout` | `168h` | `WithIdleTimeout` |
| `max_lifetime` | `720h` | `WithMaxLifetime` |
| `cleanup_interval` | `10m` | |
| `csrf.enabled` | `true` | |
| `csrf.trusted_origins` | | other origins allowed to send unsafe requests, e.g. `https://admin.example.com` |
| `csrf.bypass` | | ServeMux patterns that skip the check, e.g. `POST /oauth/token` (`WithCSRFBypass`): endpoints called cross-origin by design that don't use the session cookie |

Code-only: `WithStore(store)`, `WithClock(now)` for tests.

### Plain HTTP during development

Chrome and Firefox accept `Secure` cookies on `http://localhost`, so the defaults work locally. For other plain-HTTP hosts, set `cookie.secure: false` together with a name without the `__Host-` prefix, such as `cookie.name: sid`. Startup fails if `__Host-` is combined with an insecure cookie, because browsers would silently drop it.

## Log out everywhere

Sessions can carry an owner. `auth.Login` sets it to the user's subject; elsewhere use `s.SetOwner(id)`.

```go
sm.DestroyOwner(ctx, userID, nil)                     // after a password change or account lock
sm.DestroyOwner(ctx, userID, session.From(ctx))       // "log out my other devices"
```

The memory, SQL and Redis (`redis.NewSessionStore`) stores index sessions by owner. A custom store without the index makes `DestroyOwner` return `ErrNoOwnerIndex`.

## Custom stores

Implement `session.Store` (`Load`, `Save`, `Delete`, `DeleteExpired`), and `session.OwnerStore` (`DeleteOwner`) for log out everywhere. Keys are already hashed. `Load` may return expired records, because the manager checks `Expires` itself. Run `sessiontest.Run(t, store)` in the store's tests.
