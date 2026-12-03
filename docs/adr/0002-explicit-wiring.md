# 0002 — Explicit constructor wiring, no registry or DI

**Status:** accepted · 2026-12-02

Go has no classpath scanning, and `init()` self-registration means hidden global state. Modules are wired in `main.go`:

```go
app := core.New()
pg := postgres.New(app)
sess := session.New(app, pg)
app.Run()
```

- Constructors take `app` (config, loggers, router, lifecycle) plus typed dependencies, so a missing dependency is a compile error.
- Construction order is a valid dependency order, so Start runs in that order and Stop in reverse. No topological sort is needed.
- Constructors do no I/O. They record errors on `app`, and `Run` reports every error at once.
- No reflection-based DI and no global state.

The `starter` bundle was dropped (ADR-0010).
