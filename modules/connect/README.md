# connect

Serves [ConnectRPC](https://connectrpc.com) services on the app's main port. Every service speaks Connect, gRPC and gRPC-Web, next to the REST API and SPA.

```go
c := connect.New(app)
c.Handle(greetv1connect.NewGreetServiceHandler(&greeter{}, c.Options()...))
```

Generate code with `buf generate` (`protoc-gen-go` + `protoc-gen-connect-go`).

## Zero-config behaviour

- **Transport:** the core server speaks HTTP/1.1, HTTP/2 and h2c, so gRPC works behind Caddy (`reverse_proxy h2c://app:8080`) and directly in development.
- **Middleware:** handlers sit behind the app's middleware (request IDs, logging, auth, CORS), like any other route.
- **`c.Options()`** gives handlers:
  - OpenTelemetry RPC spans and metrics (global providers from `modules/telemetry`; no-ops without it)
  - error logging for server-side codes (`Internal`, `Unknown`, `DataLoss`)
  - panic recovery to `Internal`
  - a 4 MiB request message limit
- **Body limit:** services mounted with `c.Handle` are exempt from `server.max_body_bytes`, which would count a whole stream. `read_max_bytes` limits each message instead, so client streams can be longer than 4 MiB and messages can be larger when you raise it.
- **Health:** `grpc.health.v1.Health` answers from the app's readiness checks, for the empty service name and every registered service. Unknown services get `NotFound`. It is on the public port, so an answer is reused for `health_cache` (1s) and the checks never run more than once at a time, however often anonymous callers ask.
- **Reflection:** off by default. With `reflection: true`, gRPC server reflection (v1 and v1alpha) lists the registered services, so `grpcurl` and Postman work without proto files. It is on the public port and needs no credentials, so anyone could list every service and message, admin RPCs included. Turn it on in development (`TEGEL_CONNECT_REFLECTION=true`), not in production.
- `connect.Peer(ctx)` gives the caller's address inside handlers.

## Configuration (`connect` section)

| Key | Default |
|---|---|
| `reflection` | `false` |
| `health` | `true` |
| `health_cache` | `1s` (`0`: run the readiness checks on every call) |
| `telemetry` | `true` |
| `read_max_bytes` | `4194304` (`0`: unlimited) |

Long-lived streams are cut off by the server's `server.write_timeout` (60s). Raise it for streaming services.

## Escape hatches

- `c.Options(extra...)` appends your own interceptors or options.
- Mount handlers yourself with `app.Mount(path, handler)` to skip health/reflection registration for them. They stay under `server.max_body_bytes`; wrap them in `middleware.MaxBody(0)` to lift it.
