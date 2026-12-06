# cache

In-memory cache with TTL, LRU eviction and single-flight loading.

```go
products := cache.New[string, ProductDTO](app, "products", cache.TTL(10*time.Minute), cache.MaxEntries(5000))

p, err := products.GetOrLoad(ctx, id, func(ctx context.Context) (ProductDTO, error) {
    return catalog.Lookup(ctx, id)
})
products.Delete(id) // after an update
```

## Zero-config behaviour

- **Expiry:** entries live for `ttl` (5 min) and are swept in the background. A full cache evicts the least recently used entry (`max_entries`, 10 000).
- **Single flight:** concurrent `GetOrLoad` misses for one key run one load and share its result, so a cold cache doesn't stampede a slow API.
  - The load runs on a context the first caller's cancellation doesn't stop, but it keeps that caller's deadline, so a loader that waits on its context can't block the key forever. Every caller still stops waiting when its own context ends.
  - Errors and panics are returned to all waiters and aren't cached.
- **Per replica:** each instance has its own cache. Use it for data that may be slightly stale; invalidate locally with `Delete`/`Clear`.
- `Stats()` reports hits, misses, evictions, loads and entries.

## Configuration (`cache_<name>` section)

| Key | Default |
|---|---|
| `enabled` | `true` (`false`: every `Get` misses, every `GetOrLoad` loads) |
| `ttl` | `5m`, or `cache.TTL` |
| `max_entries` | `10000`, or `cache.MaxEntries` |

## Shared store

`cache.WithStore(redis.NewCacheStore(rd))` keeps entries in Redis: replicas share them and they survive restarts. Values are JSON-encoded under `<prefix>cache:<name>:<key>` (a string key as it is, any other key JSON-encoded, so composite keys stay distinct and times match across replicas); `max_entries` doesn't apply (Redis's own eviction does), single flight stays per replica. Store errors count as misses and are logged, so a Redis outage slows the app down instead of breaking it. Other stores implement `cache.Store` and run `cachetest.Run`.

All methods take a `context.Context`.
