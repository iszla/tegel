# 0001 — One go.mod per module, released as a release train

**Status:** accepted · 2026-12-02

Every brick (`core`, `tegeltest`, `modules/*`) is its own Go module, and `go.work` ties them together for local development. A single repo-wide module would force every service to pull in every dependency (cloud SDKs, OTel, drivers).

Modules are tagged individually (`modules/spa/v0.3.0`). A **release train** tag (`v0.5.0`) names a compatible set of module versions (a BOM), so services upgrade to one number. The Taskfile and `scripts/release/` handle the tagging. Breaking changes are allowed before v1. After v1 they only come in major versions with a deprecation period first, and deprecated functions carry `//go:fix inline` so `go fix` can update callers. Service repos use Renovate with all tegel modules grouped into one PR.
