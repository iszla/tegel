# ratelimit

Per-key token buckets: login brute-force protection, expensive endpoints, fair use per client.

```go
login := ratelimit.New(app, "login", ratelimit.Rate{Limit: 5, Period: time.Minute})

// as middleware, per client IP
app.Routes(func(r chi.Router) {
    r.With(login.Middleware(ratelimit.ByIP)).Post("/auth/login", handler)
})

// or by hand, per username
if ok, retry := login.Allow(ctx, "user:" + username); !ok {
    ratelimit.TooMany(w, r, retry)
    return
}
login.Reset(ctx, "user:" + username) // after a success
```

## Zero-config behaviour

- `Limit` events per `Period`, refilled evenly (5/min = one every 12 s), bursts up to `Limit`.
- Denied requests get `429` problem+json with `Retry-After` (seconds).
- `ByIP` uses `r.RemoteAddr`, with IPv6 clients keyed by their /64. Behind Caddy, set `server.trusted_proxies` (the generated `compose.yaml` does), otherwise every client shares the proxy's bucket.
- Buckets live in memory per replica and are forgotten after a full idle period. With N replicas, a client gets up to N× the limit. `ratelimit.WithStore(redis.NewRateStore(rd))` shares buckets between replicas; if the store fails, requests are allowed and the error is logged (fail open).
- Past `max_keys` tracked keys, idle keys are forgotten first; only if the table is still full do new keys share one bucket, so a flood of random keys can't exhaust memory. That shared bucket still allows only `Limit` per `Period`.
- Keys longer than 128 bytes are kept as their SHA-256 (in memory and in the store), so a key taken from the request (a username) can't pin megabytes per entry.

## Configuration (`ratelimit_<name>` section)

| Key | Default |
|---|---|
| `limit` | from code |
| `period` | from code |
| `enabled` | `true` |
| `max_keys` | `100000` |

`TEGEL_RATELIMIT_LOGIN_LIMIT=10` overrides from the environment.
