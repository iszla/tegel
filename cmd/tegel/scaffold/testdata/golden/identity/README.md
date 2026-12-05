# gate

Built with [tegel](https://github.com/iszla/tegel): SQLite, Images, Migrations, Keyring, Audit log, Local storage, Tenants, Sessions, Local users, TOTP second factor, Authentication, OpenAPI (Huma), Jobs, Server-rendered pages, Web frontend (SPA).

## Develop

Requires Go 1.27+, [Task](https://taskfile.dev), Node 24+.

```sh
task web:build   # once, so there's a frontend to embed
task run         # http://localhost:8080 (API docs at /docs)
task test
```

After `git init`, run `task hooks` once. Every push then runs `task verify`, which builds the way a clean clone does: without a `go.work` and without local `replace` directives, so a missing `require` or unreleased tegel code fails before it leaves your machine.

Health: `curl localhost:9090/health/ready`.

## Deploy

`DOMAIN=example.com docker compose up -d --build` on a VPS runs the app behind Caddy with automatic HTTPS. Data lives on the `data` volume (`/data` in the container).
