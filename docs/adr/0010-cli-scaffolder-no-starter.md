# 0010 — `tegel new` scaffolder in place of a starter bundle

**Status:** accepted · 2026-12-02

With explicit wiring (ADR-0002), a starter module can't wire anything that needs dependencies, so we dropped it. `cmd/tegel new` asks which modules to include (charmbracelet/huh, with a flag for every prompt), pulls in their dependencies and generates a `main.go` that works, plus config, Taskfile, Dockerfile, compose files (Caddy, dev with air, opt-in grafana/otel-lgtm), CI, Renovate, sqlc, migrations and an optional Vite+React+TS `web/`. Module metadata lives in an embedded catalogue (`cmd/tegel/catalog/<module>/`) versioned with the release train. Generated code is kept minimal so services can upgrade with `go get` and `tegel upgrade`.
