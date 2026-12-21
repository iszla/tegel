# tegel

*Tegel* is Swedish for "brick".

tegel is a Spring Boot–style toolkit for Go. Each module is a "brick": a separately versioned Go module (HTTP server, OpenAPI, embedded SPA, database, migrations, auth, messaging, …). A backend service combines the modules it needs in a few lines of plain Go. Every module works with zero configuration and can be overridden through config or code.

```go
func main() {
    app := core.New()                   // config, logging, lifecycle, HTTP server, health
    db  := sqlite.New(app)
    migrate.New(app, db, migrations.FS)
    openapi.New(app)
    spa.New(app, web.FS)
    app.Run()
}
```

Start a new service with the CLI:

```sh
go install github.com/iszla/tegel/cmd/tegel@latest
tegel new shop --module github.com/acme/shop --with openapi,sqlite,migrate,spa
```

Or build the CLI from a checkout (`cmd/tegel` is its own module, so build it from its directory), and add `--local` to build the service against that checkout's unreleased modules:

```sh
cd cmd/tegel && go build -o ~/go/bin/tegel . && cd -
tegel new shop --module github.com/acme/shop --kit tracker --local "$PWD"
```

See [cmd/tegel](cmd/tegel/README.md) for every command and flag, and for what `--local` means for `task verify`.

> [!WARNING]
> **Kits are a starting point, not finished products, and are not production ready.** A kit (`--kit`, `tegel add kit`) is copied into your service as source code that is yours from then on. Kits are tested only by their own tests, have not been reviewed against any business's rules or laws, and change without notice. Read the code and test it for what you use it for before anyone relies on it. The CLI asks you to confirm this, or takes `--yes`.

> **Status:** early development; releases are trains of module versions (see `release/trains/` and Releasing below), and APIs still change between trains. See [STATUS.md](STATUS.md).

The design and the reasons behind it are in [docs/adr/](docs/adr/). The conventions for working in this repo are in [CLAUDE.md](CLAUDE.md).

## Getting started

### 1. Install prerequisites

| Tool | Why | Install |
|---|---|---|
| **Go 1.27+** | builds everything | https://go.dev/dl/ (or your package manager) |
| **git** | version control, release tooling | package manager |
| **Docker** or Podman | integration tests (testcontainers) | https://docs.docker.com/engine/install/ |
| [act](https://github.com/nektos/act) *(optional)* | run the GitHub workflow locally | `go install github.com/nektos/act@latest` |

Check: `go version` should print `go1.27` or newer.

### 2. Clone and bootstrap

```sh
git clone git@github.com:iszla/tegel.git
cd tegel
scripts/bootstrap.sh      # builds the pinned task + golangci-lint into .bin/
export PATH="$PWD/.bin:$PATH"   # optional: use the pinned tools directly
```

All other tools are pinned in Go modules (`tools/task`, `tools/lint`), so everyone uses the same versions as CI. You don't need to install anything globally. If you already have `task` installed globally, that works too. `task lint` always uses the pinned golangci-lint.

> **SELinux:** testcontainers' reaper needs `TESTCONTAINERS_RYUK_CONTAINER_PRIVILEGED=true`. The Taskfile sets it, so only plain `go test -tags integration` runs need it exported.

### 3. Verify

```sh
task check        # lint + unit tests for every module
scripts/ci.sh     # the full CI pipeline, exactly as GitHub Actions runs it
```

## Daily workflow

All development is test-first (TDD): write a failing test, make it pass, then refactor.

```sh
task --list                          # all tasks
task test                            # unit tests, all modules
task test-package -- ./modules/spa   # one module or package
task test-integration                # slow testcontainers tests (needs Docker)
task lint                            # golangci-lint, all modules
task fmt                             # gofumpt + goimports
task lint MODULES="core"             # limit any loop task to some modules
task affected BASE=origin/main       # modules touched by your branch, plus their dependents
scripts/ci.sh origin/main            # CI for just the affected modules
```

## Repository layout

```
core/            foundation: config, logging, lifecycle, HTTP server, health
modules/<name>/  optional modules, one go.mod each (nested allowed: modules/db/postgres)
tegeltest/       test harness for tegel apps (+ tegeltest/containers: Postgres, NATS)
cmd/tegel/       CLI: `tegel new` scaffolds a service, `tegel add kit` adds a kit
cmd/tegel/catalog/   per-module templates: imports, wiring, config, files
kits/<id>/       kits: feature areas (blog, tracker, workspace, customers, crm) copied into services as source; `task kits:sync` after changing one
examples/        runnable example apps (also e2e tests)
tools/repo/      monorepo tooling: module discovery, affected modules, releases
tools/task/, tools/lint/   pinned tool versions (outside go.work)
scripts/         bootstrap.sh, ci.sh
docs/adr/        architecture decision records
```

Every module is its own Go module and is listed in `go.work`. Modules that aren't in `go.work` are ignored by lint, test, CI and release.

## Adding a module

1. `mkdir -p modules/foo && cd modules/foo && go mod init github.com/iszla/tegel/modules/foo`
2. `go work use ./modules/foo` from the repo root.
3. To depend on a sibling module, require it as `v0.0.0` and add `replace github.com/iszla/tegel/core => ../../core`. Releases fill in real versions automatically.
4. Write a README covering the module's zero-config defaults, config keys and override options.

## CI

GitHub Actions is **disabled**: `.github/workflows/ci.yml` only runs when triggered manually. The workflow just calls `task ci:*`, so `scripts/ci.sh` locally *is* the pipeline:

```sh
scripts/ci.sh                 # all modules (like a push to main)
scripts/ci.sh origin/main     # affected modules only (like a PR)
scripts/ci.sh "" core         # one module's CI job
task ci:act                   # run the workflow YAML itself in Docker via act
```

## Releasing

Modules are versioned independently (`modules/spa/v0.3.0`) and released together as a **release train** (`v0.5.0`), which is a compatible set of versions recorded in `release/trains/`. Bumps come from [conventional commits](https://www.conventionalcommits.org/): `feat` → minor, `fix`/`perf`/`refactor` → patch, `!` → breaking.

```sh
task release:plan     # preview
task release:apply    # check, bump go.mod requires, write the BOM, commit, tag
task release:push     # push main + tags
```
