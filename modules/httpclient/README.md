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

## Configuration (`httpclient_<name>` section)

| Key | Default |
|---|---|
| `timeout` | `30s` (`0`: none) |
| `user_agent` | `<app name> (tegel)` |
| `headers` | `{}`, added when the request doesn't set them (e.g. an API key: `TEGEL_HTTPCLIENT_WEATHER_HEADERS_FILE`) |
| `retries` | `2` |
| `retry_wait_min` / `retry_wait_max` | `500ms` / `10s` |
| `rate.limit` / `rate.period` | `0` (off) / |

Code options (`WithRate`, `WithRetries`, `WithTimeout`) set defaults; config overrides them.
