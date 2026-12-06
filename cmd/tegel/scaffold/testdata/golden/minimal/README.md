# minimal

Built with [tegel](https://github.com/iszla/tegel).

## Develop

Requires Go 1.27+, [Task](https://taskfile.dev).

```sh
task run         # http://localhost:8080
task test
```

After `git init`, run `task hooks` once. Every push then runs `task verify`, which builds the way a clean clone does: without a `go.work` and without local `replace` directives, so a missing `require` or unreleased tegel code fails before it leaves your machine.

Health: `curl localhost:9090/health/ready`.

The app listens on `:8080` and the management server on `127.0.0.1:9090`. When those ports are taken, set `TEGEL_SERVER_ADDR=:8081` and `TEGEL_MANAGEMENT_ADDR=127.0.0.1:9091`. `go run . config print` shows every setting.

## Deploy

`DOMAIN=example.com docker compose up -d --build` on a VPS runs the app behind Caddy with automatic HTTPS.
