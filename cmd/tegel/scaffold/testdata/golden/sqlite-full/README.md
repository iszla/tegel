# shop

Built with [tegel](https://github.com/iszla/tegel): Telemetry (OpenTelemetry), SQLite, Migrations, OpenAPI (Huma), Web frontend (SPA).

## Develop

Requires Go 1.27+, [Task](https://taskfile.dev), Node 24+.

```sh
task web:build   # once, so there's a frontend to embed
task run         # http://localhost:8080 (API docs at /docs)
task test
```

After `git init`, run `task hooks` once. Every push then runs `task verify`, which builds the way a clean clone does: without a `go.work` and without local `replace` directives, so a missing `require` or unreleased tegel code fails before it leaves your machine.

Health: `curl localhost:9090/health/ready`.
Metrics: `curl localhost:9090/metrics`.

To see traces and metrics in Grafana (http://localhost:3000):

```sh
docker compose -f compose.dev.yaml -f compose.observability.yaml up
```

## Deploy

`DOMAIN=example.com docker compose up -d --build` on a VPS runs the app behind Caddy with automatic HTTPS. Data lives on the `data` volume (`/data` in the container).
