# gate

Built with [tegel](https://github.com/iszla/tegel): Swedish numbers, SQLite, Images, Migrations, Keyring, Audit log, Local storage, Tenants, Sessions, Local users, TOTP second factor, Authentication, OpenAPI (Huma), Jobs, Server-rendered pages, Languages, Web frontend (SPA).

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

The keyring needs a key to start. `task run` and `task dev` create a development key in `keyring.key` (`task keys`, git-ignored) and pass it in `TEGEL_KEYRING_KEYS_FILE`. Running `go run .` or the binary yourself needs the same: `TEGEL_KEYRING_KEYS_FILE=keyring.key go run .`. Never use that key in production: create one there with `keyring generate` (see `compose.yaml`).

Create the first user; the password (at least 8 characters) is prompted for, or read from stdin:

```sh
task keys   # once: the development key
TEGEL_KEYRING_KEYS_FILE=keyring.key go run . users create admin --role admin
```

## Deploy

`DOMAIN=example.com docker compose up -d --build` on a VPS runs the app behind Caddy with automatic HTTPS. Data lives on the `data` volume (`/data` in the container).
