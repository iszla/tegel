# openapi

Typed, validated HTTP handlers with a generated **OpenAPI 3.1** spec and docs UI, using [Huma v2](https://huma.rocks) on tegel's chi router.

```go
api := openapi.New(app, openapi.WithTitle("Shop API"), openapi.WithVersion("1.0.0"))

huma.Get(api, "/api/todos/{id}", func(ctx context.Context, in *struct {
    ID int `path:"id" minimum:"1"`
}) (*TodoResponse, error) { ... })
```

Requests and responses use DTOs with explicit `json` tags, never domain or database structs.

## Zero-config defaults

- Spec at `/openapi.json` and `/openapi.yaml`.
- Docs UI ([Scalar](https://scalar.com)) at `/docs`.
- Schemas at `/schemas/{name}`.
- Validation errors are `422 application/problem+json`, the same format as tegel's other errors (RFC 9457).
- 5xx responses never carry the error text. A handler that returns a plain error gets `500` with detail `unexpected error occurred`; the error itself, and the `errs` of an explicit `huma.Error5xx…`, are logged by the `openapi` logger. 4xx errors keep their `errors[]` details.
- Responses contain exactly the DTO: Huma's `$schema` fields and `Link` headers are turned off.
- Operations go through all of core's middleware (request ID, access log, security headers, CORS, body limit).
- Register operations before the app starts. Registering after start panics, because the router is already serving.

## Configuration (`openapi` section)

| Key | Default | Code option |
|---|---|---|
| `title` | app name | `WithTitle` |
| `version` | `0.1.0` | `WithVersion` |
| `description` | | `WithDescription` (Markdown) |
| `spec_path` | `/openapi` | |
| `docs_path` | `/docs` (empty disables) | `WithDocsPath` |
| `docs_renderer` | `scalar` | `WithDocsRenderer` (`scalar`, `stoplight`, `swagger-ui`) |
| `schemas_path` | `/schemas` (empty disables) | |

Config overrides code options. To export the spec without serving it (for client generation), use `json.Marshal(api.OpenAPI())`.

## Raw routes next to Huma

Huma is for JSON APIs. Protocols with their own formats (Atom/RSS feeds, WebDAV, file uploads, legacy endpoints whose clients expect plain-text errors) go on the same router as plain chi handlers. They pass through the same core middleware and can share the same auth:

```go
a := auth.New(app, auth.Session(sm), users.Basic("dav"), tokens)

app.Routes(func(r chi.Router) {
    r.Route("/feeds", func(r chi.Router) {
        r.Use(a.Require())                       // same authenticators as the API
        r.Get("/", feedRoot)                     // writes application/atom+xml itself
        r.Get("/attachments/{id}", func(w http.ResponseWriter, r *http.Request) {
            files.ServeFile(w, r, pathFor(r), files.Options{})
        })
    })
})
```

Raw routes don't appear in the OpenAPI spec. To document one anyway, register a Huma operation with the same path whose handler returns `files.Stream`/`huma.StreamResponse`, or describe it in the API description.
