# 0008 — ConnectRPC for gRPC

**Status:** accepted · 2026-12-02

ConnectRPC mounts on the main chi server and port, so it shares middleware, auth and logging. It speaks gRPC, gRPC-Web and Connect/JSON, which means classic grpc-go clients work. That requires HTTP/2, so core enables h2c, and proxies must speak HTTP/2 to the backend. The module registers `grpcreflect` and `grpchealth`. Code generation uses buf.

**Amended 2026-12-06:** reflection is off by default (`connect.reflection: false`). It is served on the public port without credentials, so it listed every service and message schema, admin RPCs included, to anonymous callers. Services turn it on for development (`TEGEL_CONNECT_REFLECTION=true`). gRPC health stays on by default; its answers are cached briefly (`connect.health_cache`) so anonymous callers can't run the readiness checks once per call.
