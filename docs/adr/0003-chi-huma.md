# 0003 — chi + Huma v2 for HTTP and OpenAPI

**Status:** accepted · 2026-12-02

chi is the router, because it's `net/http`-compatible and has a mature middleware ecosystem. Huma v2 adds typed, code-first handlers that generate OpenAPI 3.1 and handle validation. The `openapi` module serves the spec and a docs UI without extra code from the service. Errors use RFC 9457 problem+json. Handlers expose DTOs only, never domain or DB structs.
