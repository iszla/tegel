# tenant

Tells which tenant a request belongs to, so code that stores data per tenant (kits, see ADR-0012) can filter every query by it.

```go
tenants := tenant.New(app) // middleware on the main router

app.Routes(func(r chi.Router) {
    r.With(tenant.Required).Get("/blog", func(w http.ResponseWriter, r *http.Request) {
        id := tenant.From(r.Context())               // "default" in single mode
        link := tenant.Prefix(r.Context()) + "/blog" // "/acme/blog" in path mode
        // SELECT … WHERE tenant_id = ?
    })
})

for _, id := range tenants.All() { // jobs: once per tenant
    refresh(tenant.With(ctx, id))
}
```

## Zero-config behaviour

- **Single mode:** every request belongs to tenant `default`. A single-tenant service changes nothing, and its data is ready for more tenants later.
- `tenant.Required` answers 404 (problem+json) to a request with no tenant: an unknown host or path. Routes without it (health, login) work for every request.
- `tenant.From(ctx)` **panics** when ctx has no tenant: a query without one could read every tenant's rows, so that is a bug, not a case to handle. `tenant.Lookup(ctx)` returns `(id, ok)` for code where no tenant is fine.
- Tenant IDs are 1–63 lowercase letters, digits and `-`. `tenant.CheckID(id)` checks one, for commands that take an ID from a person.

## Configuration (`tenant` section)

| Key | Default | |
|---|---|---|
| `mode` | `single` | `single`, `host` or `path` |
| `default` | `default` | the tenant in single mode |
| `hosts` | | host mode: host name → tenant. The port is ignored, case too |
| `tenants` | | path mode: the tenants; the first path segment picks one |

```yaml
tenant:
  mode: host
  hosts:
    blog.acme.com: acme
    news.beta.org: beta
```

`TEGEL_TENANT_HOSTS="blog.acme.com=acme,news.beta.org=beta"` sets hosts from the environment.

**Path mode** removes `/<tenant>` before routing, so `/acme/blog` is served by the `/blog` route, and the same routes work in every mode. Build links with `tenant.Prefix(ctx)`.

## Resolving a tenant is not access control

In host and path mode the client picks the tenant: the Host header or the first path segment. `tenant.Required` only checks that the tenant exists; it doesn't check that the caller belongs to it. `auth` roles are global, so `tenant.Required` plus `a.Require(auth.Roles("editor"))` lets an editor of `acme` edit `beta` by opening `/beta/…`.

As soon as a service has more than one tenant, check membership on every tenant route: use `modules/authz` (members, roles and grants per tenant; `az.Require` on routes), or your own check against the tenant in ctx.

## Testing that tenants stay apart: `tenanttest`

```go
tenanttest.Schema(t, db, "blog_posts", "blog_tags")
```

Checks that each table has a `NOT NULL tenant_id` and that every unique index or constraint other than the primary key includes it. A unique `slug` without `tenant_id` would let one tenant's post block another's. SQLite and Postgres.

```go
tenanttest.Isolation(t, func(ctx context.Context) error {
    return posts.Create(ctx, Post{Slug: "hello"})
}, map[string]tenanttest.Probe{
    "by slug": func(ctx context.Context) (bool, error) { p, err := posts.BySlug(ctx, "hello"); return p != nil, err },
    "list":    func(ctx context.Context) (bool, error) { ps, err := posts.List(ctx); return len(ps) > 0, err },
})
```

Seeds as tenant A, then runs each probe as A, where it must find the data (otherwise it proves nothing), and as B, where it must not. Give it one probe for every way your code reads data.

There is no row-level security: SQLite has none, and these checks hold for both databases.

## Escape hatches

- `tenant.With(ctx, id)` sets the tenant for jobs, commands and tests.
- `Resolver.Base(id)` is where a tenant's pages start (`/acme`, `//acme.example`, or empty in modes without an address per tenant), for links from one tenant to another.
- `Resolver.Middleware` can be mounted by hand on a sub-router; `tenant.New` already adds it to the main router.
