# auth/oidc

Sign-in with an OpenID Connect provider (Keycloak, Entra ID, Auth0, Zitadel, Google, …).

```go
sm := session.New(app, session.WithStore(session.NewSQLStore(db)))
o := oidc.New(app, oidc.WithSession(sm))         // browser login (BFF)
a := auth.New(app, auth.Session(sm), o.Bearer()) // cookies for the SPA, JWTs for API clients
```

```yaml
oidc:
  issuer: https://login.example.com/realms/shop
  client_id: shop
  client_secret: ...            # better: TEGEL_OIDC_CLIENT_SECRET_FILE=/run/secrets/oidc
  roles_claim: realm_access.roles
```

## Browser login (BFF)

With `WithSession`, the module serves:

| Route | |
|---|---|
| `GET /auth/login?return_to=/orders/7` | Starts the authorization code flow with PKCE (S256), `state` and `nonce`, kept in the session. A session created for the attempt expires after 10 minutes unless the login completes, so anonymous hits don't fill the session store. |
| `GET /auth/callback` | Checks `state`, exchanges the code on the server, verifies the ID token and its nonce, calls `auth.Login`, then redirects to `return_to`. |
| `POST /auth/logout` | Destroys the session and redirects to the provider's `end_session_endpoint` (RP-initiated logout) with `id_token_hint`, or to `post_logout_redirect_url`. |

Tokens never reach the browser; it only holds the HttpOnly session cookie. This is the backend-for-frontend pattern from the IETF *OAuth 2.0 for Browser-Based Applications* draft.

- `return_to` must be a local path without backslashes or control characters; anything else falls back to `/`.
- Provider errors (`?error=access_denied`) and forged or expired `state` give a problem response and never sign anyone in.
- Keep `session.cookie.same_site` at `lax`. The callback is a redirect from the provider, and browsers leave `strict` cookies off it when the provider is on another site, so every login would fail with "invalid or expired login attempt". The module logs a warning at start when the session cookie is `strict`.
- Logout is a `POST`, so it is protected by session's CSRF check. A link on another site can't log users out.
- The session keeps the principal from the login, roles included, and the module doesn't ask the provider again. Register the back-channel logout URI (below) so changes there take effect at once. Without it, they wait until the session ends (`session.max_lifetime`, 30 days by default; services made with `tegel new` set 24 hours; lower `idle_timeout` with it, which may not be longer). You can also end sessions yourself with `sm.DestroyOwner(ctx, sub, nil)`.

## Back-channel logout

`POST /auth/backchannel-logout` receives [OpenID Connect Back-Channel Logout](https://openid.net/specs/openid-connect-backchannel-1_0.html) tokens. It is on whenever `WithSession` is used. Register `https://<your domain>/auth/backchannel-logout` at the provider (Keycloak: "Backchannel logout URL", with "session required" off). The provider must be able to reach it.

Every valid logout token ends all of the user's sessions, on all devices. Tokens must have `sub`; one with only `sid` is refused. API tokens aren't sessions, so a plain logout leaves them alone.

A provider can say why, with more members in the token's `events`. They are named after OpenID's RISC and CAEP events. This needs `WithUserStore` and `a.CheckSubjects(users.Active)`:

| Event (`https://schemas.openid.net/secevent/…`) | Effect |
|---|---|
| `risc/event-type/account-disabled` | API tokens are refused until the user is enabled or signs in again |
| `risc/event-type/account-enabled` | API tokens work again |
| `risc/event-type/account-purged` | the user is refused for good, and `OnDelete` functions run |
| `caep/event-type/token-claims-change` | `claims` at `roles_claim` replace the stored roles. Lost roles also leave API tokens; added ones come with the next sign-in |

```go
users.OnDelete(tokens.RevokeSubject) // delete the API tokens of deleted users
```

A deleted user's name stays, so what they wrote still shows who wrote it, but `SearchPeople` no longer finds them. If a step fails, the answer is a 500 and the provider should retry. Messages older than the latest one don't change the status or roles. Access tokens the provider issued itself (`Bearer()`) work until they expire.

## Users

An OpenID provider doesn't tell a service who its users are, only who just signed in. `WithUserStore(db)` keeps that (table `tegel_oidc_users`, from `oidc.Migrations`), so names can be shown next to what people did:

```go
users := oidc.New(app, oidc.WithSession(sm), oidc.WithUserStore(db))
a := auth.New(app, auth.Session(sm))
a.CheckSubjects(users.Active)
```

- Each browser sign-in stores the user's ID (`sub`), username, name, email and roles as the provider gives them then. Someone who has never signed in isn't known.
- `users` is an `auth.Directory`: `People(ctx, ids)`, `SearchPeople(ctx, q, limit)` (name and username, any case) and `SignInURL()`. `Get` and `Users` return everything stored.
- `Active` refuses users the provider reported as disabled or deleted, and drops roles missing at the latest sign-in or report from sessions and API tokens. Without back-channel logout, someone removed at the provider keeps their API tokens until you revoke them (`Tokens.RevokeAll`).
- Calling the API with a bearer token doesn't record anyone.
- `app users list` shows who has signed in and their IDs, e.g. for `app authz grant-owner`.

## Bearer tokens

`o.Bearer()` validates JWT access tokens against the provider's signing keys (JWKS, cached; a token with an unknown key ID refetches it, at most every 10 seconds, and a failed fetch answers 503): issuer, audience (`audience`, default `client_id`), expiry and signature. ID tokens are refused even when their audience matches: they carry `nonce`, `at_hash` or `c_hash` (or Keycloak's `typ: ID`), and an ID token only proves a login to the client. The ID token from the login flow stays in the session for `id_token_hint` at logout. Bearer tokens that aren't JWTs are left to other authenticators, such as `auth.NewTokens`. For bearer-only APIs, leave out `WithSession` and set `issuer` and `audience`.

## Principal mapping

| Principal | Claim |
|---|---|
| `Subject` | `sub` |
| `Name` | `name`, else `preferred_username`, else `email` |
| `Roles` | the array at `roles_claim` (a dot path: `roles`, `groups`, `realm_access.roles`, …) |
| `Attrs["email"]` | `email` |
| `Attrs["username"]` | `preferred_username` |

## Limiting who gets in

`allowed_domains` lets in only accounts that belong to your organisation's domains. Others get a 403 at sign-in and nothing is stored about them. Bearer tokens follow the same rule (401).

```yaml
oidc:
  allowed_domains: [example.com, example.se]
```

Providers differ in how they vouch for a domain, so `provider` says which claims count. Left out, it follows from `issuer`: Google and Microsoft are recognised, all others are `standard`.

| `provider` | An account belongs to a domain when | For |
|---|---|---|
| `standard` | `email` is in it and `email_verified` is true (OpenID Connect Core) | Keycloak, grind, Zitadel, Auth0, … |
| `google` | `hd`, the Workspace domain, is it | Google |
| `microsoft` | `email` is in it and `xms_edov` is true | Entra ID |

- **Don't set `standard` for Google or Microsoft.** A personal Google account can have a verified work address, also from a job its owner has left, and in Entra an admin can give a user any address.
- An account without the claims is refused. With `standard`, the provider has to mark addresses as verified, and access tokens need the claims too if you use `Bearer()`.
- Domains match exactly, in any case: list subdomains one by one.
- Changing it doesn't end sessions or tegel's own API tokens that exist already.
- If the provider can decide who may use an app (Keycloak, grind and Entra can), that also works, and per person or group.

### Google

```yaml
oidc:
  issuer: https://accounts.google.com
  client_id: ….apps.googleusercontent.com
  allowed_domains: [example.com]   # your Google Workspace domains
```

Register `https://<your domain>/auth/callback` as an authorized redirect URI at Google. Without `allowed_domains`, an app whose audience is *External* lets in anyone with a Google account once it is published. What else to know:

- **Roles:** Google sends none, so `Roles` is empty. With `authz`, make the first owner with `app authz grant-owner <tenant> <user-id>` (`app users list` shows the IDs).
- **Logout** ends the session in your app only. The next sign-in may go through without a question.
- **Removed people:** Google has no back-channel logout. Sessions last until they expire, and API tokens until you revoke them.
- **Bearer tokens:** Google's access tokens aren't JWTs, so `Bearer()` can't check them. Use `auth.NewTokens` for API clients.

### Microsoft Entra ID

```yaml
oidc:
  issuer: https://login.microsoftonline.com/<tenant ID>/v2.0
  client_id: …
  allowed_domains: [example.com]   # optional
```

An issuer with your tenant ID already limits sign-in to accounts in your tenant, guests included. `allowed_domains` narrows that further, for example to keep guests out. It needs the optional claims `email` and `xms_edov` in the app's ID tokens; without them everyone is refused. `common`, `organizations` and `consumers`, for accounts of any organisation, aren't supported and stop the app at start.

## Provider availability

Discovery runs at start. If the provider is unreachable, the app still starts with a warning and discovery is retried on first use. Until then, logins and bearer checks answer `503`. A failed attempt is remembered for 5 seconds, during which requests answer `503` at once; after that, one request retries (10 s client timeout) and requests arriving meanwhile wait for its result, or for their own context to end.

## Configuration (`oidc` section)

| Key | Default | Notes |
|---|---|---|
| `issuer` | | required |
| `client_id`, `client_secret` | | `client_id` is required for the login flow |
| `scopes` | `openid profile email` | |
| `redirect_url` | derived from the request | must match the provider's registered redirect URI. Behind a proxy, `X-Forwarded-Proto: https` is honoured. In tenant path mode the derived URL is `/<tenant>/auth/callback`: register one per tenant and leave this empty |
| `audience` | `client_id` | `aud` required in bearer tokens |
| `roles_claim` | `roles` | `WithRolesClaim` |
| `login_path`, `callback_path`, `logout_path` | `/auth/login`, `/auth/callback`, `/auth/logout` | |
| `post_logout_redirect_url` | | sent as `post_logout_redirect_uri`; must be registered at the provider |
| `backchannel_logout`, `backchannel_logout_path` | `true`, `/auth/backchannel-logout` | see [Back-channel logout](#back-channel-logout) |
| `allowed_domains` | | domains whose accounts may come in, e.g. `[example.com]`. Empty lets in everyone the provider does. See [Limiting who gets in](#limiting-who-gets-in) |
| `provider` | from `issuer` | `standard`, `google` or `microsoft`: how `allowed_domains` tells an account's domain |
| `signing_algs` | provider's discovery list | signature algorithms to accept, e.g. `[RS256]`. Empty accepts what the provider lists that tegel verifies (RS, PS, ES, EdDSA and ML-DSA-65). When a token uses one of those that the provider hadn't listed (grind lists ML-DSA-65 once an app uses it), the provider is asked again, at most every 10 seconds. Set it to narrow what is accepted; it is then never widened |

Code-only: `WithHTTPClient` (for example with `telemetry.Transport`).
