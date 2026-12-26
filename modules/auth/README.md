# auth

Works out who is calling (the `Principal`) and guards routes by role. You pick the ways a caller can authenticate by passing *authenticators*:

| Authenticator | Credential | Typical client |
|---|---|---|
| `auth.Session(sm)` | session cookie, set by `auth.Login` | your SPA (BFF pattern) |
| `auth.NewTokens(app, db)` | `Authorization: Bearer tok_…`, revocable, stored hashed | devices, scripts, integrations |
| `auth.Bearer(name, verify)` | `Authorization: Bearer …` checked by your function | custom tokens; `auth/oidc` uses it for JWTs |
| `auth.Basic(name, verify)` | HTTP Basic | clients that can't do better (WebDAV clients), over HTTPS only |

```go
sm := session.New(app, session.WithStore(session.NewSQLStore(db)))
tokens := auth.NewTokens(app, db, auth.WithTokenPrefix("shop_"))
a := auth.New(app, auth.Session(sm), tokens)

app.Routes(func(r chi.Router) {
    r.Post("/login", func(w http.ResponseWriter, r *http.Request) {
        // check the password, then:
        _ = auth.Login(r.Context(), &auth.Principal{Subject: "42", Name: "anna", Roles: []string{"admin"}})
    })
    r.With(a.Require(auth.Roles("admin"))).Get("/admin/stats", stats)
})

// in any handler
p, ok := auth.From(ctx)
```

## Zero-config behaviour

- Every request runs through the authenticators in order. The first one that accepts it sets the principal, and `Principal.Scheme` records which one. Requests without credentials stay anonymous and reach public routes.
- Credentials that are **present but wrong** get `401` on every route, public ones included, unless a later authenticator accepts them. A bad token is never silently treated as anonymous.
- An authenticator failure (for example a database outage) is a `500` problem, logged with the scheme name. Details are never leaked to the client.
- `Require(...)` answers anonymous requests with `401` and a `WWW-Authenticate` challenge for each scheme. A principal the rules reject gets `403`. Both are `application/problem+json`.
- `auth.Login` returns an error outside the session middleware (the app has no `session.New`), where the login would be lost.
- Session cookies don't send a challenge, so browsers never pop up a login dialog for the SPA.
- **Revoked users:** sessions and tokens remember who logged in. `a.CheckSubjects(check)` runs `check` on every accepted principal; it returns `ErrInvalidCredentials` (401) for one that has lost access, nil for subjects it doesn't manage. It gets a copy of the principal and may narrow it (`users.Active` drops roles the user has lost). A rejected session principal leaves the request anonymous instead of 401, so the browser can still reach public pages, log in as someone else and log out; the session itself is kept, so re-enabling the user restores it. With `auth/local`, wire `a.CheckSubjects(users.Active)` so disabled and deleted users are refused on their next request, on every scheme. It costs one primary-key lookup per authenticated request.
- **Requests that stay open,** such as event streams, would go on after a sign-out. `auth.Recheck(ctx)` tells whether the principal would still be accepted: it reads the session or API token again, without extending it or marking it as used, and runs `CheckSubjects`. Other schemes aren't authenticated again, only checked for `Expires` and `CheckSubjects`; an authenticator of your own can implement `Reauthenticator`. Use it as `sse.Options{Recheck: auth.Recheck}`.

## Rules

| Rule | Meaning |
|---|---|
| `auth.Roles("admin", "editor")` | at least one of these roles |
| `auth.Schemes("dav")` | authenticated by one of these schemes (e.g. device-only sync routes: `auth.Schemes("token")`) |
| `auth.Challenge("bearer")` | send only these challenges with 401. Use it to avoid Basic login dialogs on API routes. Defaults to `Schemes`, else all |
| `auth.Guests()` | let guests in as well; without it they get 403 |

## Guests

Someone without an account, let in to one resource through a link (ADR-0029):

```go
p := auth.NewGuest(tenantID, "retro:"+id, name, 24*time.Hour) // subject guest:<128 random bits>, no roles
err := auth.Login(ctx, p)

r.With(a.Require(auth.Guests())).Get("/retros/{id}", h) // in h: p.GuestOf(tenantID, "retro:"+id) or a member
```

Every other `Require` refuses a guest with 403, and `authz` gives it no grants. A principal with `Expires` in the past is anonymous (session) or refused (other schemes); to remove one guest early, reject it in `CheckSubjects`.

## API tokens

```go
tok, info, err := tokens.Issue(ctx, auth.TokenSpec{
    Principal: auth.Principal{Subject: user.ID, Name: "Backup agent", Roles: []string{"device"}},
    Label:     "Backup agent",
    Expires:   time.Time{}, // never
})
// show tok once; store info.ID to manage it
tokens.List(ctx, user.ID)      // label, roles, created, expires, last used
tokens.Revoke(ctx, info.ID)
tokens.RevokeAll(ctx, user.ID)  // e.g. on password change
```

- Tokens are `<prefix>` followed by 32 random bytes, base64url-encoded. Only their SHA-256 hash is stored.
- **Tenants:** a token issued with a tenant in ctx (`modules/tenant`), or with `TokenSpec.Tenant`, only authenticates requests for that tenant; anywhere else it is rejected as invalid (401). Construct `tenant.New` before `auth.New` so the tenant is known when tokens are checked. `List` with a tenant in ctx shows only that tenant's tokens. Tokens issued without a tenant, including those from before this column existed, work for every tenant. `RevokeAll` revokes across all tenants, for password changes.
- `last_used` is updated at most once a minute.
- Bearer tokens without the prefix are left to the other authenticators, so `Tokens` and an OIDC bearer authenticator can sit side by side.
- The table `tegel_api_tokens` comes from `auth.Migrations` (`migrations/V1__auth_tokens_init.sql`), which `tegel` copies into the service's `migrations/`. `NewTokens` checks it at start and never creates or alters it; databases from tegel v0.3 or older start once on v0.4.x first.

## Huma

```go
api := openapi.New(app)
sec := humaauth.Install(api, a) // before registering operations
huma.Register(api, sec.Protect(huma.Operation{Method: http.MethodGet, Path: "/api/admin/stats"}, auth.Roles("admin")), stats)
```

`Install` adds the schemes to `components.securitySchemes`. `Protect` sets the operation's `security`, documents `401`/`403` and the required roles, and enforces the rules.

## Testing

`auth.WithPrincipal(ctx, p)` puts a principal on a context, for handler unit tests and for background jobs that act on behalf of a user.

## Not here (yet)

- Password users, hashing and first-run admin bootstrap: `auth/local`.
- Who the users are, whichever module signs them in: `auth.Directory` (`People`, `SearchPeople`, `SignInURL`), implemented by `auth/local` and `auth/oidc`. Take it instead of either module in code that shows or picks people.
- OIDC: `auth/oidc`.
