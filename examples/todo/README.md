# examples/todo

A complete tegel service and the repo's end-to-end test. It combines:
- `core`
- `db/sqlite`
- `migrate`
- `openapi`: Huma operations with DTOs only
- sqlc queries, with search done through `LIKE` (the text is escaped, so `%` and `_` match literally)
- `spa`: a React + Vite frontend embedded in the binary

```
main.go                    core.New() → server.Wire(app, web.Dist()) → app.Run()
internal/server/           wiring + e2e tests (real HTTP against the whole app)
internal/todo/             Huma operations; store rows are mapped to DTOs
internal/store/            sqlc-generated (do not edit)
queries/todo.sql           sqlc queries
migrations/V1__*.sql       Flyway-style migrations, embedded
web/                       React app; openapi.json + src/client/ (hey-api) are generated
```

## Run it

```sh
cd web && npm ci && npm run build && cd ..   # builds web/dist, embedded by go:embed
go run .                                     # http://localhost:8080, docs at /docs
go run . migrate info                        # migration status
go run . config print                        # effective config and where each value came from
```

Data goes to `data/app.db`. Health is on the management port: `curl localhost:9090/health/ready`.

## Develop

```sh
cd web && npm run dev                                       # Vite on :5173
TEGEL_SPA_DEV_PROXY=http://localhost:5173 TEGEL_LOG_FORMAT=pretty go run .
```

Open http://localhost:8080. The Go app serves `/api` and proxies everything else to Vite, with HMR. Dev and prod use the same origin, so there's no CORS.

After changing SQL or handlers:

```sh
../../.bin/sqlc generate      # `task tools:sqlc` installs the pinned sqlc binary (no CGO)
cd web && npm run api         # `go run . openapi` → openapi.json → typed client
```

`TestCommittedSpecIsUpToDate` fails if you forget the second step. The Go tests don't need Node: they serve an in-memory frontend.
