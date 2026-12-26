# tegel

A Spring Boot–style toolkit for Go: versioned "bricks" (modules) that service repos combine to build backend services for client businesses quickly.

See `STATUS.md` for current work, `BACKLOG.md` for upcoming modules, and `docs/adr/` for the reasons behind the decisions below.

## Commands

- `task lint` — golangci-lint v2 across all modules
- `task test` — unit tests for every module (via `go.work`)
- `task test-package -- ./modules/spa` — test a single module/package (use this, not `go test` directly)
- `task tidy MODULES="modules/x"` — go mod tidy, failing fast on a missing `replace`
- `task test-integration` — slow testcontainers tests (`//go:build integration`); run only when working on that behaviour or in CI
- `task lint MODULES="core modules/spa"` — any loop task can be limited to a subset of modules
- `task affected BASE=origin/main` — modules touched by a change, plus everything that depends on them
- `task release:plan` / `task release:apply` / `task release:push` — release train (logic in `tools/repo`)
- `scripts/ci.sh [base-ref] [module]` — run the CI pipeline locally, exactly as GitHub Actions does
- `task ci:act` — run the workflow YAML itself through nektos/act (for debugging the workflow file)

## CI

GitHub Actions is **disabled** (`.github/workflows/ci.yml` only has `workflow_dispatch`). The workflow only calls `scripts/bootstrap.sh` and `task ci:*`, so all pipeline logic lives in the Taskfile and runs the same locally. Tool versions are pinned in standalone modules `tools/task` and `tools/lint`. They stay outside `go.work` on purpose (heavy, conflicting dependency trees) and are built into `.bin/` by `scripts/bootstrap.sh`. Bump a tool with `cd tools/lint && GOWORK=off go get -tool <pkg>@<version>`. Module discovery follows `go.work`, so a module that isn't listed there is invisible to lint, test, CI and release.

## Layout

```
go.work                # local dev across all modules
core/                  # go.mod — config, logging, lifecycle, chi server, middleware, health, problem+json, mgmt port
tegeltest/             # go.mod — in-process app harness (used by service repos too)
tegeltest/containers/  # go.mod — testcontainers helpers: Postgres (fresh DB per test), NATS
modules/<name>/        # one go.mod per module; nested modules allowed (modules/db/postgres)
cmd/tegel/             # CLI: `tegel new`, `tegel add kit`, `tegel upgrade`, `tegel sync`
cmd/tegel/catalog/     # per-module templates: deps, main.go lines, files, config snippet
examples/              # runnable apps, also the e2e tests
kits/<id>/             # kits (ADR-0012): runnable services + kit.yaml, copied into services as source; not released. `task kits:sync` after changing one; a kit that requires others holds synced copies of them (ADR-0024)
tools/repo/            # go.mod (not released) — module discovery, affected modules, release train
release/trains/        # BOM per train (vX.Y.Z.json), written by release:apply
docs/adr/              # architecture decision records
docs/swedish.md        # how Swedish texts in the kits are written, and the word list
```

Module path: `github.com/iszla/tegel/<dir>`. Tags are per module (`modules/db/postgres/v0.3.0`), grouped into a release train (`v0.5.0`), which is a compatible set of versions.

**Requiring a sibling module:** add `require github.com/iszla/tegel/<dir> v0.0.0` plus `replace github.com/iszla/tegel/<dir> => ../<relative path>` and add the module to `go.work`. `replace` isn't inherited: a module needs a `replace` for every tegel module in its *transitive* dependency graph. Otherwise `go mod tidy` tries to fetch the module from GitHub and can hang on git credentials. Use `task tidy MODULES="modules/x"`: it forbids fetching tegel modules (`GOVCS`), so a missing replace fails at once and names the module. `go work sync` is separate (`task work:sync`) because it rewrites many go.mod files. Consumers ignore `replace`. `release:apply` rewrites the require versions to the train's versions, commits, and tags. Conventional commits decide the bump (`feat` → minor, `fix`/`perf`/`refactor` → patch, `!` → major, which means minor before v1). Modules whose dependencies were bumped get a patch release.

Go version: track the latest Go release only (currently 1.27).

## Development rules

- **TDD for everything.** Write a failing test first, then make it pass, then refactor. No production code without a test that drove it. Every module ships with tests; `examples/` provide e2e coverage.
- **Explicit wiring, no reflection, no globals.** Constructors take `app` plus typed dependencies: `session.New(app, pg)`. Construction order = start order; stop runs in reverse. No `init()` registration, no DI container. See ADR-0002.
- **Constructors never do I/O.** They read their config section from `app` and register Start/Stop/health hooks. Connections open in `Start`. Constructors don't return errors: they record config/validation errors on `app`, and `app.Run()` reports them all at once.
- **Entry point is `core.New()`** (package `core` in `core/`). Modules call `app.Bind(section, &cfg)` with defaults pre-filled, register `app.Hook`, `app.Health().Add`, `app.Routes`/`app.Use`/`app.ManagementRoutes`, `app.Command`. See `core/README.md`.
- **Config precedence:** framework defaults → code options → YAML file → env (`TEGEL_<SECTION>_<KEY>`, `_FILE` suffix reads from a file). Each module owns one namespaced section.
- **Logging:** modules get named loggers from core (`app.Logger("db")`), never `slog.Default()`. Levels per logger name are set centrally under `log.levels`.
- **Core must not import optional dependencies.** OTel, cloud SDKs, DB drivers and similar belong in their own modules. Optional modules hook into core through `app` (middleware, routes, hooks), never the other way around.
- **A module imports another only for what it can't work without.** A service builds everything its modules import. For one method or an optional part, take a small interface or a func instead (`authz.Recorder`, `webhooks.Access`). `tools/repo/deps_test.go` guards the ones that matter.
- **API uses DTOs only.** Never expose domain or DB structs in Huma handlers; use DTOs with explicit json tags.
- **Search uses LIKE.** Never SQLite FTS5.
- **Migrations are Flyway-style** (`V1__name.sql`, `R__name.sql`, checksums, forward-only) via `modules/migrate`. Modules never create tables: their SQL ships in `modules/<m>/migrations/` (`<pkg>.Migrations`), the CLI copies it into services (`tegel sync`), and modules only `CheckTables` at start. See ADR-0020.
- **Browser code of modules** is plain JavaScript with types in `modules/<m>/browser/`, tested in Node through `go test`. Shared Svelte components are in `modules/ui` (ADR-0032; its README has the demo and tests). `tegel sync` copies it into services' `web/src/tegel/`; run `task kits:sync` after changing it. See ADR-0031.
- Every module README documents its zero-config defaults, config keys and override options.

## Stack

chi + Huma v2 (OpenAPI 3.1) · yaml + mapstructure (`config:"…"` tags) · slog · pgx / modernc sqlite · sqlc · Watermill · ConnectRPC · OTel · charmbracelet/huh (CLI) · testcontainers-go

## Deploy target

Self-hosted by default: Docker on a VPS, with Caddy in front for TLS and HTTP/2 to the app. Locally, the same setup runs through `compose.dev.yaml`. Generated services also get an opt-in `compose.observability.yaml` running `grafana/otel-lgtm`.
