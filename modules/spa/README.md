# spa

Serves a single-page app (Vite + React/Vue/Svelte, …) embedded in the Go binary.

```go
//go:embed all:web/dist
var web embed.FS

dist, _ := fs.Sub(web, "web/dist")
spa.New(app, dist)
```

## Zero-config defaults

- Served at `/`. Real files are served as-is. Any other path without a file extension (`/todos/7`) gets `index.html`, so client-side routing works.
- A missing file *with* an extension (`/missing.js`) is a `404` problem, not HTML.
- Paths under `/api` never fall back to `index.html`, so unknown API routes return `404 application/problem+json`. Routes registered by other modules always take precedence.
- Caching:
  - `/assets/*` (Vite's hashed output) gets `public, max-age=31536000, immutable`.
  - Everything else, including `index.html`, gets `no-cache` plus a content `ETag`, so browsers revalidate and get `304`.
- Startup fails with a clear error if `index.html` is missing ("was it built?").

## Development

Set `TEGEL_SPA_DEV_PROXY=http://localhost:5173` to proxy every SPA request to the Vite dev server, including hot-reload websockets. The embedded files are ignored in that mode.

## Configuration (`spa` section)

| Key | Default | Code option |
|---|---|---|
| `path` | `/` | `WithPath("/app")` (`/app` redirects to `/app/`) |
| `index` | `index.html` | `WithIndex` |
| `exclude` | `/api` | `WithExclude(...)` (replaces the list) |
| `immutable_prefixes` | `/assets/` | `WithImmutablePrefixes(...)` |
| `dev_proxy` | | |
