# ssr

Server-rendered HTML pages with `html/template`, for pages that should work without JavaScript: login forms, account pages, emails rendered in the browser. Single-page apps use [`spa`](../spa) instead.

```go
//go:embed templates static
var web embed.FS

pages := ssr.New(app, web)
app.Routes(func(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(pages.Protect) // CSRF protection for every unsafe method
		r.Get("/login", func(w http.ResponseWriter, r *http.Request) {
			pages.Render(w, r, "login", loginPage{})
		})
		r.Post("/login", func(w http.ResponseWriter, r *http.Request) {
			var in loginPage
			errs, err := ssr.Decode(r, &in)
			// … validate, errs.Add("username", "Required") …
			if errs.Any() {
				in.Errors = errs
				pages.RenderStatus(w, r, http.StatusUnprocessableEntity, "login", in)
				return
			}
			pages.Flash(w, "info", "Welcome back")
			ssr.Redirect(w, r, "/account") // 303
		})
	})
})
```

## Templates

```
templates/layouts/base.html     {{define "base"}}<html>…{{block "content" .}}{{end}}…{{end}}
templates/partials/flashes.html shared by every page
templates/login.html            {{template "base" .}}{{define "content"}}…{{end}}
templates/account/home.html     rendered as "account/home"
static/css/app.css              <link href="{{asset "css/app.css"}}">
```

Every page is parsed together with all layouts and partials, so pages can override blocks independently. Templates are parsed at start: a broken template fails startup, not a request. Rendering goes to a buffer first, so a template error becomes a plain 500, never half a page.

Dot in a template is a `View`:

| Field | |
|---|---|
| `.Data` | what the handler passed |
| `.CSRFField` | the hidden input every POST form needs |
| `.CSRFToken` | the raw token, for an `X-CSRF-Token` header from scripts |
| `.Nonce` | for inline `<script nonce="{{.Nonce}}">` / `<style>` |
| `.Flashes` | one-time messages (`.Kind`, `.Message`) |
| `.Path` | request path, for navigation highlighting |

## Security defaults

- **Content-Security-Policy:** a new nonce on every response. `DefaultCSP` allows no inline script without the nonce, no framing (`frame-ancestors 'none'`), and forms only to the same site (`form-action 'self'`). Change it with `WithCSP` or the `csp` key; `{nonce}` is replaced. Chrome also applies `form-action` to redirects after a form POST, so an app that posts a login form and then redirects to another origin (an OIDC provider) must drop or widen `form-action`.
- **Caching:** pages are sent with `Cache-Control: no-store`, so they never sit in shared caches.
- **`Protect`:** blocks cross-origin browser requests using Go's `CrossOriginProtection` (Fetch Metadata / Origin). It also requires the form token, which covers old browsers. The token is a double-submit cookie (`__Host-csrf`, HttpOnly, SameSite=Lax), stable for the browser session so several tabs work. Safe methods pass through. In an upload form (`multipart/form-data`), put `.CSRFField` before the file inputs: `Protect` reads only up to the token and leaves the upload for the handler to stream.
- **Cookies:** use the `__Host-` prefix, so sibling subdomains can't set or overwrite them.

## Forms and flashes

- **`Decode`:** fills a struct from `form:"name"` tags (`form:"name,trim"` trims spaces). It handles string, bool (checkboxes), int/int64 and []string. Unparsable numbers become `FieldErrors`. Bodies are capped at 1 MiB; uploads belong in [`files`](../files).
- **`FieldErrors`:** `Add`, `Has`, `Get` and `Any`. A nil value is safe to use in templates: `{{with .Data.Errors.Get "username"}}`.
- **`Flash`:** stores one message for the next rendered page, typically before a `Redirect`.

## Static assets

`{{asset "css/app.css"}}` returns `/static/css/app.<hash>.css`:
- **Hashed URLs:** served with `Cache-Control: immutable` for a year.
- **Unhashed or stale-hash URLs:** still work, but get `no-cache` with an ETag.

## Development

Set `TEGEL_SSR_DEV_DIR=./web` (the directory holding `templates/` and `static/`). Templates and assets are then reloaded from disk on every request. Use plain HTTP locally with `TEGEL_SSR_COOKIE_SECURE=false`.

## Config (`ssr`)

| Key | Default | |
|---|---|---|
| `dev_dir` | none | reload `templates/` and `static/` from this directory on every request |
| `static_path` | `/static` | where `static/` is served |
| `cookie_secure` | `true` | Secure + `__Host-` cookies; turn off only for plain-HTTP development |
| `csp` | `ssr.DefaultCSP` | Content-Security-Policy; `{nonce}` is replaced per response |
