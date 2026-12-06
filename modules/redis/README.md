# redis

The app's shared Redis client ([go-redis](https://github.com/redis/go-redis)). Valkey, Dragonfly and other Redis-compatible servers work too. The Redis backends of `cache`, `ratelimit` and `session` take it.

```go
rd := redis.New(app)
products := cache.New[string, Product](app, "products", cache.WithStore(redis.NewCacheStore(rd)))
rd.Client().Incr(ctx, rd.Key("visits")) // or use the client directly
```

## Zero-config behaviour

- **Lifecycle:** the connection is checked at start (a failure stops startup) and closed at stop. The readiness check `redis` pings the server.
- **Key prefix:** every key tegel modules write starts with `<app name>:`, so several apps can share a server. `rd.Key(parts...)` builds keys with the same prefix.

## Backends for other modules

| Module | Store | |
|---|---|---|
| `cache` | `redis.NewCacheStore(rd)` | `SET … PX`; `Clear` uses `SCAN` + `UNLINK`, never `KEYS` |
| `ratelimit` | `redis.NewRateStore(rd)` | GCRA in one Lua script: atomic, one key per bucket, expires when full |
| `session` | `redis.NewSessionStore(rd)` | hash per session with a TTL; owner sets for log out everywhere |

```go
session.New(app, session.WithStore(redis.NewSessionStore(rd)))
login := ratelimit.New(app, "login", ratelimit.Rate{Limit: 5, Period: time.Minute}, ratelimit.WithStore(redis.NewRateStore(rd)))
```

Each store passes its module's conformance suite (`cachetest`, `ratelimittest`, `sessiontest`).

## Configuration (`redis` section)

| Key | Default |
|---|---|
| `url` | required: `redis://[user:pass@]host:6379/0`, `rediss://` for TLS |
| `prefix` | `<app name>:` |
| `dial_timeout` / `read_timeout` / `write_timeout` | `5s` / `3s` / `3s` |
| `pool_size` | go-redis default (10 per CPU) |

Use `TEGEL_REDIS_URL_FILE` when the URL carries a password. `containers.Redis(t)` gives integration tests a server.
