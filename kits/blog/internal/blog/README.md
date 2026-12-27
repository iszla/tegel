# blog (kit)

A blog: posts written in a rich text editor, image uploads, preview links, permalinks, a main feed with tags and search, and RSS. It was copied into this service by `tegel add kit blog` (or `tegel new --kit blog`) and is this service's own code now. Change anything; there are no updates to merge.

> [!WARNING]
> This kit is a starting point and not production ready. It is tested only by its own tests and has not been reviewed against any business's rules or laws. Read the code and test it for what you use it for before anyone relies on it.

## Where things are

| | |
|---|---|
| `internal/blog/` | Go: storage (`posts.go`, `images.go`), the TipTap renderer (`render.go`), public pages (`pages.go`), RSS (`feed.go`), the editor API (`api.go`), wiring (`blog.go`) |
| `migrations/V<n>__blog_*.sql` | the tables, numbered after this service's migrations |
| `views/templates/blog/`, `views/templates/layouts/blog.html`, `views/static/blog/` | the public pages and their CSS |
| `web/src/blog/` | the editor (Svelte + TipTap), mounted at `/admin/blog` in `web/src/main.ts`; in tenant path mode at `/<tenant>/admin/blog`, and its API calls and sign-in go under the same prefix |

## What it does

- **Public pages** (server-rendered, no JavaScript): `/blog` (newest first, paged, `?q=` searches titles and text with `LIKE`, case-insensitive for any letter, Å and Ö included), `/blog/{slug}`, `/blog/tags/{tag}`, `/blog/rss.xml` and `/blog/tags/{tag}/rss.xml` (RSS 2.0, whole posts).
- **Writing** at `/admin/blog`: writers create and edit their own posts until they are published; editors edit anything, publish now or at a set time, and unpublish. Preview links (`/blog/preview/{id}?t=…`) work for 24 hours for anyone who has one, and aren't indexed.
- **Permalinks:** the slug comes from the title. Changing a published post's slug makes the old one answer `301` to the new one.
- **Bodies** are stored as TipTap JSON and rendered to HTML by `render.go` when published, from a fixed set of nodes and marks: no HTML from the browser is ever stored or served. Links must be `http(s)`, `mailto` or site paths; images must be the blog's own. Anything else is left out and logged.
- **Images** go through the `images` module (JPEG and PNG only, metadata stripped). Widths 640/1280/1920 are made by the `blog-image-variants` job each minute, oldest first; until then the original is served. An image whose variants fail doesn't hold up the rest, and one whose original is missing or unreadable is served as its original from then on (the job reports it).
- **Tenants:** every row has `tenant_id`, and every query filters by it (see CLAUDE.md).

## Who may write

`blog.UserAuthors(users, tenants, az)` maps the service's users: role `admin` or `blog-editor` is an editor, `blog-writer` a writer.

- With passwords (`auth/local`), create one with `go run . users create anna --role blog-editor` (the service's README shows the keyring variable it needs).
- With an OpenID provider (`auth/oidc`), the roles come from the provider: put people in groups with those names and set `oidc.roles_claim` to the claim that lists them. `SignInURL` makes the editor send people there.

For another user system, implement `blog.Authors` (two methods) and pass it in `main.go`.

Those roles are global, but tenants are not: with more than one tenant (`tenant.mode` `host` or `path`), a role counts only in the tenants where the user is an `authz` member (ADR-0014). Add members with `az.AddMember(tenant.With(ctx, "acme"), userID)`, or make someone owner, and so member, with `app authz grant-owner acme <user-id>`. A signed-in user without a blog role there (not a member, or no role at all) gets `403`, and the editor says which roles are needed. In `single` mode (the default) membership isn't needed.

## Configuration (`blog` section)

| Key | Default | |
|---|---|---|
| `prefix` | `/blog` | where the public pages live |
| `title`, `description` | `Blog`, empty | shown in pages and RSS |
| `base_url` | the request's host | for absolute links in RSS, e.g. `https://example.com`. Set it in production: without it the links follow the request's `Host` and `X-Forwarded-Proto`, so the feed is sent `Cache-Control: private` (`public` with it) |
| `page_size` | `10` | posts per page |
| `date_format` | `2 January 2006` | Go time layout |

Previews need a keyring key (`keyring` section).
