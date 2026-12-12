# portal

Built with [tegel](https://github.com/iszla/tegel): SQLite, Migrations, Tenants, Sessions, OpenID Connect sign-in, Authentication, Authorization, OpenAPI (Huma), Web frontend (SPA).

## Develop

Requires Go 1.27+, [Task](https://taskfile.dev), Node 24+.

```sh
task web:build   # once, so there's a frontend to embed
task run         # http://localhost:8080 (API docs at /docs)
task test
```

After `git init`, run `task hooks` once. Every push then runs `task verify`, which builds the way a clean clone does: without a `go.work` and without local `replace` directives, so a missing `require` or unreleased tegel code fails before it leaves your machine.

Health: `curl localhost:9090/health/ready`.

The app listens on `:8080` and the management server on `127.0.0.1:9090`. When those ports are taken, set `TEGEL_SERVER_ADDR=:8081` and `TEGEL_MANAGEMENT_ADDR=127.0.0.1:9091`. `go run . config print` shows every setting.

Users sign in with your OpenID provider. Register this service there as a client with redirect URI `http://localhost:8080/auth/callback`, and set `oidc.issuer` and `oidc.client_id` in `config.yaml` and the secret in `TEGEL_OIDC_CLIENT_SECRET`. `go run . users list` shows who has signed in.

Also register `https://<your domain>/auth/backchannel-logout` as back-channel logout URI, if the provider has that setting. Then someone disabled or deleted there loses access here at once. Without it, sessions end after `session.max_lifetime` (24 hours in `config.yaml`).

Over plain HTTP, browsers other than on `localhost` drop the secure session cookie.

## Deploy

`DOMAIN=example.com docker compose up -d --build` on a VPS runs the app behind Caddy with automatic HTTPS. Data lives on the `data` volume (`/data` in the container).
