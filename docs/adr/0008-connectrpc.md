# 0008 — ConnectRPC for gRPC

**Status:** accepted · 2026-12-02

ConnectRPC mounts on the main chi server and port, so it shares middleware, auth and logging. It speaks gRPC, gRPC-Web and Connect/JSON, which means classic grpc-go clients work. That requires HTTP/2, so core enables h2c, and proxies must speak HTTP/2 to the backend. The module registers `grpcreflect` and `grpchealth`. Code generation uses buf.
