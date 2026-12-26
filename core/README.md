# core

The foundation of every tegel service:
- layered config
- central logging
- module lifecycle
- the HTTP server with default middleware
- RFC 9457 errors
- health checks
- the management port
- CLI commands

```go
func main() {
    app := core.New()
    app.Routes(func(r chi.Router) {
        r.Get("/hello", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hi")) })
    })
    app.Run()
}
```

## Zero-config defaults

- Main server on `:8080`. It speaks HTTP/1.1 and **h2c** (HTTP/2 without TLS) so gRPC and Connect clients work behind a proxy.
- Default middleware, in order:
  1. request ID (a safe `X-Request-Id` is kept when it comes from one of `server.trusted_proxies`, otherwise one is generated; it's echoed in the response)
  2. access log (logger `http.access`; one record per request, including those that panicked)
  3. panic recovery (500 problem+json, logged with the stack trace)
  4. security headers
  5. CORS (off until origins are configured)
  6. 4 MiB body limit (413 problem+json)
- 404 and 405 responses are `application/problem+json` and include `request_id`.
- Management port `127.0.0.1:9090` (loopback; scaffolded Dockerfiles set `:9090` for the container network and don't publish it):

  | Endpoint | Purpose |
  |---|---|
  | `/health/live`, `/health/ready`, `/health` | probes (JSON; 200 or 503) |
  | `/info` | name, version (`core.Version()`), VCS revision, Go version, uptime |
  | `/loggers` (GET), `/loggers/{name}` (PUT `{"level":"debug"}`, DELETE) | runtime log levels; `root` is the root logger |
  | `/debug/pprof/` | profiling, only with `management.pprof: true` |

- Readiness is down until every module has started, and goes down again as soon as shutdown begins.
- JSON logs at `info` on stdout.

## Configuration

Precedence, lowest to highest:
1. defaults
2. code options
3. `config.yaml` in the working directory, if it exists
4. `--config file.yaml` files, which can be repeated
5. env vars `TEGEL_<SECTION>_<KEY>`

`_FILE` env vars read their value from a file (Docker secrets), e.g. `TEGEL_DB_PASSWORD_FILE=/run/secrets/db`. Slices take `a,b` and maps take `k=v,k2=v2` (a key given twice is an error). Setting both `NAME` and `NAME_FILE` is an error.

Unknown keys, unknown sections, `TEGEL_` env vars that no key reads (a misspelling) and invalid values all fail startup, and every error is reported at once. Run `<binary> config print` to see each effective value and where it came from. It redacts values whose key looks secret (`password`, `secret`, `token`, `api_key`, …), passwords in URLs (`user:pass@` and `?password=`), and fields a module tags `secret:"true"` (for a map, the keys stay visible and the values are redacted).

| Key | Default | |
|---|---|---|
| `app.name` | binary name | used in logs and `/info` |
| `log.level` | `info` | `debug`, `info`, `warn`, `error` |
| `log.format` | `json` | `json`, `text`, `pretty` (colored, for development) |
| `log.output` | `stdout` | `stdout`, `stderr` or a file path. Commands other than `serve` log `stdout` output to stderr, so their own output stays pipeable. |
| `log.add_source` | `false` | |
| `log.levels` | | per logger, hierarchical: `{db: debug, http.access: warn}` |
| `server.addr` | `:8080` | |
| `server.read_header_timeout` | `5s` | |
| `server.read_timeout` | `30s` | |
| `server.write_timeout` | `1m` | |
| `server.idle_timeout` | `2m` | |
| `server.shutdown_timeout` | `30s` | for the server drain; requests still open then are cut off. Module stop hooks get the same time again. A second SIGINT/SIGTERM ends the process at once |
| `server.drain_delay` | `0s` | keep serving after readiness turns down (behind load balancers) |
| `server.max_body_bytes` | `4194304` | `0` = unlimited; raise it per route with `middleware.MaxBody(n)`. It counts the whole body, so modules/connect lifts it for its services and limits each message instead |
| `server.trusted_proxies` | | IPs/CIDRs of reverse proxies whose `X-Forwarded-For` sets `r.RemoteAddr` (rightmost untrusted hop) |
| `server.hsts_max_age` | `0s` | > 0 sends `Strict-Transport-Security` |
| `server.cors.allowed_origins` | | empty = CORS off |
| `server.cors.allowed_methods` | `GET,POST,PUT,PATCH,DELETE` | |
| `server.cors.allowed_headers` | `Accept,Authorization,Content-Type,X-Request-Id,X-CSRF-Token` | |
| `server.cors.allow_credentials` | `false` | |
| `server.cors.max_age` | `5m` | |
| `server.tls.cert_file`, `server.tls.key_file` | | both or neither; usually Caddy terminates TLS |
| `management.enabled` | `true` | |
| `management.addr` | `127.0.0.1:9090` | empty = serve on the main port under `base_path` |
| `management.base_path` | `/manage` | used only when `addr` is empty; on its own address the management routes are at the root (`/health/ready`) |
| `management.pprof` | `false` | serves `/debug/pprof/`; turn on while profiling |

## Writing a module

Constructors take `app` plus typed dependencies and never do I/O. Hooks run in construction order (Stop in reverse). Servers start after every hook has started, and stop before any hook is stopped. Graceful shutdown waits for open requests, so long-lived handlers (event streams) select on `app.Stopping()`, which closes as soon as shutdown begins, and return.

```go
type Config struct {
    URL string `config:"url"`
}

func (c Config) Validate() error { /* reported with all other errors */ }

func New(app *core.App, opts ...Option) *DB {
    cfg := Config{URL: "postgres://localhost/app"}   // defaults
    for _, o := range opts { o(&cfg) }                // code options
    app.Bind("db", &cfg)                              // file + env override; errors recorded

    db := &DB{log: app.Logger("db")}
    app.Hook(core.Hook{Name: "db", Start: db.connect, Stop: db.close})
    app.Health().Add(health.Check{Name: "db", Func: db.ping})
    app.Command(core.Command{Name: "migrate", WithHooks: true, HooksUntil: "db", Run: db.migrate})
    return db
}
```

A command with `WithHooks` starts the module hooks (not the servers) around `Run`; `HooksUntil` limits that to the hooks up to and including the named one, so `migrate` doesn't start modules whose tables it is about to create.

Other extension points:
- `app.Use(mw)` adds middleware after the defaults. It's safe to call after routes were registered, because the router is built at start.
- `app.Wrap(mw)` adds middleware *outside* the defaults: it sees every request first and every response last, including panics recovered as `500`. Tracing uses it so request logs carry the trace ID.
- `app.Routes(func(chi.Router))` and `app.Mount(pattern, handler)` register routes on the main router.
- `app.ManagementRoutes(...)` registers routes on the management router (for example `/metrics`).
- `app.Logging().AddContextAttrs(...)` adds attributes to every log record (for example trace IDs).
- `app.AddError(err)` reports a construction error, such as a missing dependency.

For tests, `core.New(core.WithArgs(...), core.WithEnviron(...), core.WithWorkDir(...))` plus `app.Start(ctx)` / `app.Stop(ctx)` / `app.Handler()` run an app in-process.

## Packages

| Package | |
|---|---|
| `config` | layered loading into typed structs, with sources and redaction |
| `logging` | central slog setup, hierarchical runtime levels, context attributes |
| `health` | liveness/readiness registry and handlers |
| `middleware` | request ID, recovery, access log, security headers, CORS, body limit |
| `problem` | RFC 9457 problem details |
| `requestid` | request ID in context |
