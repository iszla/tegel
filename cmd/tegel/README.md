# tegel CLI

Scaffolds a backend service from tegel modules.

```sh
go install github.com/iszla/tegel/cmd/tegel@latest

tegel new shop --module github.com/acme/shop --with openapi,sqlite,migrate,spa
tegel new shop                 # in a terminal: prompts for anything not given as a flag
tegel modules                  # list modules
```

| Flag | |
|---|---|
| `--module` | Go module path (required) |
| `--name` | service name (default: directory name) |
| `--with` | comma-separated module ids. Required modules are added automatically (`migrate` brings `sqlite` unless `postgres` is chosen). |
| `--local <dir>` | build against a local tegel checkout (`replace` directives for every tegel module) |
| `--skip-install` | only write files: no `go mod tidy`, no npm |

`ACCESSIBLE=1` switches the prompts to plain line-based input for screen readers.

## What you get

Every service gets:
- `main.go`, with all wiring in `wire()`
- `main_test.go`, which boots the whole service with `tegeltest`
- `config.yaml`
- `Taskfile.yml` (`task run`, `dev`, `test`, `lint`, `ci`)
- a distroless `Dockerfile`
- `compose.yaml`: app plus Caddy (automatic HTTPS), plus PostgreSQL when selected
- `compose.dev.yaml` (air), GitHub CI, Renovate (tegel modules grouped as one train)
- `.gitignore`, `.gitattributes`, `CLAUDE.md`, `STATUS.md`

Modules add their own files:

| Module | Adds |
|---|---|
| `migrate` | `migrations/`, `sqlc.yaml`, `queries/`, `scripts/install-sqlc.sh` (pinned sqlc release binary, no CGO) |
| `openapi` | `internal/hello` (an example Huma operation with DTOs) |
| `spa` | `web/`: Vite, React, TypeScript 7, and with `openapi` a typed hey-api client generated from the Go handlers (`task web:api`) |

## Catalog

`catalog/modules/<id>/module.yaml` holds each module's metadata, imports, wiring snippet and config snippet. `files/` holds its extra files, and `catalog/base/` holds what every service gets. Files ending in `.tmpl` are Go templates; a template that renders empty is skipped.

After changing templates, run `go test ./scaffold -update` and review the golden diff. Then run the slow check, which generates every variant against this checkout and builds, lints and tests it:

```sh
task test-integration MODULES=cmd/tegel
```
