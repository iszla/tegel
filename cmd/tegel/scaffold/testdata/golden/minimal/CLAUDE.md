# minimal

A backend service built from [tegel](https://github.com/iszla/tegel) modules. See `STATUS.md` for current work.

## Commands

- `task run` / `task dev` — run, or live reload
- `task test` — tests; `task lint`; `task ci` — everything CI runs
- `task verify` — build as a clean clone does (no `go.work`, no local `replace`); the pre-push hook (`task hooks`) runs it, so run it before committing work that depends on tegel changes
- `go run . config print` — effective config and where each value came from

## Rules

- **TDD.** Write a failing test first. `main_test.go` shows how to start the whole service in-process with `tegeltest`.
- **Explicit wiring** in `wire()` in `main.go`. Constructors take `app` plus typed dependencies. Construction order = start order. No globals, no `init()`.
- **Config** comes from `config.yaml` and env vars `TEGEL_<SECTION>_<KEY>`. Secrets use `_FILE`. Never commit secrets.
- Upgrade tegel modules together (Renovate groups them as one release train).
