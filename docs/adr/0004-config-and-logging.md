# 0004 — Layered config (koanf) and central logging (slog)

**Status:** accepted · 2026-12-02

**Amended 2026-12-02 (implementation):** we didn't use koanf. Binding is driven by the target struct's keys, which is what makes env names with underscores (`server.read_timeout` → `TEGEL_SERVER_READ_TIMEOUT`) and map keys with dots (`log.levels.http.access`) unambiguous, and it gives exact per-key sources for `config print`. That left koanf contributing only YAML parsing, so `core/config` uses `go.yaml.in/yaml/v3` plus `go-viper/mapstructure/v2` directly. Unknown keys and unknown top-level sections are startup errors.

**Amended 2026-12-06:** the struct tag is `config:"…"`. The old `koanf:"…"` tag is no longer read (removed 2026-12-12, before v0.5.0).

Config precedence: framework defaults → code options → YAML file → env (`TEGEL_<SECTION>_<KEY>`). An env var with a `_FILE` suffix reads its value from a file, for Docker secrets. Each module owns a namespaced section. Startup fails fast on invalid config, and `config print` shows the effective config and where each value came from.

Logging is configured in one `log:` section: `level`, `format` (json/text/pretty), `output`, `add_source`, and `levels` keyed by hierarchical logger name (`messaging` covers `messaging.nats`). Modules use `app.Logger("name")`. Request ID and trace ID are added from context. Levels can be changed at runtime on the management port.
