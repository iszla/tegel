# httpclient

Outbound HTTP clients with sane defaults: one `*http.Client` per external API, configured under its own section.

```go
weather := httpclient.New(app, "weather",
    httpclient.WithRate(60, time.Minute),     // the API's published limit
    httpclient.WithTransport(tel.Transport(nil)), // optional: OTel spans + metrics
)
req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.example.com/v1/forecasts", body)
req.Header.Set("Idempotency-Key", "...") // lets a POST be retried
res, err := weather.Do(req)
```

## Zero-config behaviour

- **Timeout:** 30 s for the whole call, including retries and rate-limit waits.
- **User-Agent:** `<app name> (tegel)` unless the request sets one. Scrapers should set something identifiable.
- **Retries:** 2 retries on connection errors and 429/502/503/504, with exponential backoff and full jitter (500 ms → 10 s).
  - Only idempotent methods are retried (GET, HEAD, OPTIONS, PUT, DELETE), plus any request with an `Idempotency-Key` header. A body is retried only when it can be replayed, which is always the case with `http.NewRequest` from bytes or strings.
  - `Retry-After` (seconds or a date) is honoured. When it asks for longer than `retry_wait_max`, the 429/503 is returned to you instead of blocking.
- **Rate limit:** per host, off by default. With `WithRate(limit, period)` requests wait their turn (respecting the context), so you don't need `time.Sleep` pacing.
- **Logging:** retries at warn, every request at debug, under logger `httpclient` with `client=<name>`.

## SSRF guard (opt-in)

Clients that call URLs users supply (webhooks, link previews, imports) must not reach the service's own network. `WithBlockPrivate()` turns the guard on for a client:

```go
hooks := httpclient.New(app, "webhooks", httpclient.WithBlockPrivate())
_, err := hooks.Do(req)
if errors.Is(err, httpclient.ErrBlocked) { ... } // refused, not retried
```

- Refused: loopback, private (RFC 1918, `fc00::/7`), link-local (including `169.254.169.254` metadata), carrier-grade NAT, unspecified, multicast, broadcast, documentation and reserved ranges. IPv4 addresses inside IPv6 (mapped, NAT64, 6to4) count as their IPv4 part. `httpclient.Public(addr)` is the check.
- The check runs when a connection is dialled, on the address DNS resolved to. Every redirect dials again and is checked again, and a name that resolves to a public address first and a private one later (DNS rebinding) is caught at the dial that matters.
- The guarded client never uses a proxy (`HTTP_PROXY` is ignored): the guard has to see the real destination.
- It needs the base transport to be an `*http.Transport` (the default). A `WithTransport` wrapper, such as telemetry's, is a startup error; wrap the returned client's `Transport` instead.
- Tests and internal targets: `allow_private` lists addresses or CIDRs to let through, e.g. `TEGEL_HTTPCLIENT_WEBHOOKS_ALLOW_PRIVATE=127.0.0.1/32` for an `httptest` server.

## Configuration (`httpclient_<name>` section)

| Key | Default |
|---|---|
| `timeout` | `30s` (`0`: none) |
| `user_agent` | `<app name> (tegel)` |
| `headers` | `{}`, added when the request doesn't set them (e.g. an API key: `TEGEL_HTTPCLIENT_WEATHER_HEADERS_FILE`). Not added after a redirect to another host, so the key stays with the API |
| `retries` | `2` |
| `retry_wait_min` / `retry_wait_max` | `500ms` / `10s` |
| `rate.limit` / `rate.period` | `0` (off) / |
| `block_private` | `false` (`true` with `WithBlockPrivate`) |
| `allow_private` | `[]`, addresses or CIDRs the guard lets through (comma-separated in env) |

Code options (`WithRate`, `WithRetries`, `WithTimeout`, `WithBlockPrivate`) set defaults; config overrides them.
