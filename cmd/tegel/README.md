# tegel CLI

Scaffolds a backend service from tegel modules.

```sh
go install github.com/iszla/tegel/cmd/tegel@latest

tegel new shop --module github.com/acme/shop --with openapi,sqlite,migrate,spa
tegel new shop                 # in a terminal: prompts for anything not given as a flag
tegel modules                  # list modules and what each needs (added with it)
tegel kits                     # list kits and the modules each needs
tegel new shop --module github.com/acme/shop --kit blog
tegel add kit blog --dir shop  # into an existing service that has every module the kit needs
go run github.com/iszla/tegel/cmd/tegel@latest upgrade --dir shop  # raise tegel's modules to the latest release, then sync
tegel sync --dir shop          # copy the modules' new migrations and update their browser files
```

| Flag | |
|---|---|
| `--module` | Go module path (required) |
| `--name` | service name (default: directory name) |
| `--with` | comma-separated module ids. Required modules are added automatically (`migrate` brings `sqlite` unless `postgres` is chosen, and a database brings `migrate`). |
| `--kit` | comma-separated kits; the modules and kits they need are added |
| `--local <dir>` | build against a local tegel checkout (`replace` directives for every tegel module). Such a service fails `task verify`, `task ci` and the pre-push hook on purpose until it requires released versions instead; skip `task hooks` meanwhile |
| `--skip-install` | only write files: no `go mod tidy`, no npm |
| `--verbose` | show the output of go and npm (by default only a failing step shows it); also for `tegel add kit` |
| `--yes` | accept that kits are a starting point and not production ready, without being asked; also for `tegel add kit`. Without it, a terminal asks and anything else stops before writing a file. |

## Upgrading

`tegel upgrade` raises every tegel module in `go.mod` to the version in the CLI's own release, so run the latest CLI: `go run github.com/iszla/tegel/cmd/tegel@latest upgrade`. An older one that is installed says so and changes nothing. Then it runs `go mod tidy` and what `tegel sync` does, and checks that the code compiles.

- Modules with a `replace`, or newer than the release, stay as they are.
- If the new versions can't be resolved, `go.mod` and `go.sum` are put back.
- If the code no longer compiles, the upgrade stays and the errors are shown. The [changelog](../../CHANGELOG.md) says what to change.
- A module whose migrations the service had none of before gets none now: the service builds with it but doesn't use its tables. If it does, name the module: `tegel migrations audit`.

## Module migrations

Modules never create tables. Each one with tables ships its SQL as `migrations/V<n>__<module>_<what>.sql`, and the CLI copies the ones your service doesn't have yet into its `migrations/`, numbered after your own. Every table is then in your migration history and in git, where you can review it. The modules that count are the ones whose packages the service builds (`go list -deps`), at the versions in its `go.mod`. `tegel new` and `tegel add kit` copy for all of them. `tegel sync` copies only for modules the service has some migrations of, and names the others: a service can build with a module without using its tables, because another module imports it. A service without `migrate` gets none, since nothing would apply them. A copied file is recognised by its name after the version (`V7__audit_init.sql` is audit's `V1__audit_init.sql`), so running `tegel sync` again after an upgrade copies only new ones. A module whose tables or columns are missing refuses to start and says so.

`tegel migrations` does this part of `tegel sync` alone. After you add a module yourself, name it to get its first ones: `tegel migrations audit auth/oidc`.

## Browser files

`sse` and `live` come with JavaScript for the browser. In a service with a frontend build (`web/package.json`) the same commands copy it to `web/src/tegel/`: `import { live } from "./tegel/live.js"`. The files belong to tegel and change with its versions, so `tegel sync` replaces old ones. Their first line has the version and a hash. A file you have edited is left alone, with a message. Services without a build serve the files from the modules instead; see the modules' READMEs.

`ui` comes with Svelte components, which go to `web/src/tegel/ui/` in the same way when `web/package.json` has `svelte`. The first time, `web/src/theme.css` is written too, if there is none; tegel never changes it after that.

A file that its module no longer has is removed. If you have edited it, it stays, with a message.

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
| `spa` | `web/`: Vite, Svelte 5, TypeScript 7 and tegel's [components](../../modules/ui/README.md), with a first page, a list of pages (`routes.ts`), the look (`theme.css`) and a test. With `openapi` also a typed hey-api client generated from the Go handlers (`task web:api`) |

The kits' screens are still React (ADR-0032), so `tegel new --kit` with such a kit makes a React frontend, without the components. `i18n` sets up translations of the frontend (Lingui) only there; in a Svelte one it covers what Go writes, and the components have English and Swedish of their own.

## Kits

> [!WARNING]
> **Kits are a starting point and not production ready.** They are tested only by their own tests, have not been reviewed against any business's rules or laws, and change without notice. Read the code and test it for what you use it for before anyone relies on it. `tegel new --kit` and `tegel add kit` show this and ask before writing anything, or take `--yes`.

A kit is a feature area (a blog, a CRM) copied into the service as source that the service then owns (ADR-0012). It has no version and gets no updates; fixes that must reach every service live in modules.

- The kit's files land in the service's own layout (`internal/<kit>/`, `views/templates/<kit>/`, `web/src/<kit>/`), with Go imports rewritten to the service's module.
- Its migrations are renumbered after the service's highest version, so there is one migration history.
- `.tegel/kits.json` records each kit's train and the hash of every file copied, for a later diff against tegel's copy.
- `tegel new --kit` wires the kit into `main.go` and its screen into `web/src/App.tsx`. `tegel add kit` never edits your code: it copies the files, runs `go get`/`go mod tidy`/`npm install`, and prints the wiring for both files. It stops, copying nothing, when the service lacks a module the kit needs, has tegel modules older than the train, already has the kit, has a Svelte frontend while the kit's screens are React, or has a file the kit would overwrite.

What each kit serves (see `internal/<kit>/README.md` in the service for the rest):

| Kit | URLs |
|---|---|
| `blog` | public pages at `/blog`, `/blog/{slug}`, `/blog/tags/{tag}`; RSS at `/blog/rss.xml`; the editor at `/admin/blog` |
| `tracker` | in the workspace, at `/app/tracker` |
| `crm` | deals, follow-ups and reports, at `/app` (adds `customers` and `workspace`) |
| `customers` | companies and people, at `/app/customers` (adds `workspace`) |
| `workspace` | the app at `/app`, which the business kits add their pages to |

In tenant path mode each URL starts with `/<tenant>`. Kits need a signed-in user: create one with `go run . users create <name> --role admin` (see the service's README).

Kits live in the repo's `kits/<id>/`: each is a runnable service plus a `kit.yaml` (`requires`, `copy`, `imports`, `wire`, `web`: the screen's component, module and path regexp, or `area`: its part of the workspace's screen, `npm`). A kit that requires others holds copies of their files, so it runs on its own (ADR-0024): change the kit they came from, never the copy. `task kits:sync` updates the copies and exports every kit into `cmd/tegel/_kits/`, which the CLI embeds; a test fails when the two differ. `kit/testdata/kits/greet` is a tiny kit for the CLI's own tests.

## Catalog

`catalog/modules/<id>/module.yaml` holds each module's metadata, imports, wiring snippet and config snippet. `files/` holds its extra files, and `catalog/base/` holds what every service gets. Files ending in `.tmpl` are Go templates; a template that renders empty is skipped.

After changing templates, run `go test ./scaffold -update` and review the golden diff. Then run the slow check, which generates every variant against this checkout and builds, lints and tests it:

```sh
task test-integration MODULES=cmd/tegel
```
