# files

Serve files with Range, ETag and Content-Disposition, and receive uploads streamed to temp files. Works from plain handlers and from Huma operations. No config section: everything is per call.

```go
// plain handler (raw routes)
files.ServeFile(w, r, doc.Path, files.Options{Name: doc.Title + ".pdf"})
files.ServeFS(w, r, thumbnails, id+".jpg", files.Options{Inline: true, CacheControl: "public, max-age=86400"})

// Huma operation
huma.Get(api, "/documents/{id}/file", func(ctx context.Context, in *Input) (*huma.StreamResponse, error) {
    return files.Stream(doc.Path, files.Options{Name: doc.Title + ".pdf"}), nil
})

// uploads (register as a raw route: Huma would buffer the body)
app.Routes(func(r chi.Router) {
    r.With(auth.Require(auth.Roles("admin"))).Post("/api/documents/upload", func(w http.ResponseWriter, r *http.Request) {
        ups, form, err := files.Receive(w, r, files.UploadOptions{
            MaxBytes: 500 << 20, Dir: inboxDir, MaxFiles: 20, Accept: []string{".pdf", ".zip"},
        })
        if err != nil {
            files.WriteError(w, r, err) // 413, 415, 400
            return
        }
        for _, u := range ups { _ = u.MoveTo(filepath.Join(archive, u.Filename)) }
    })
})
```

## Zero-config behaviour

**Serving**
- Range requests (206) and conditional requests (`If-None-Match`, `If-Modified-Since`, `If-Range`) via `http.ServeContent`.
- The default ETag comes from size and mtime. `Cache-Control: no-cache` by default: clients revalidate, and unchanged files cost a 304.
- `Content-Disposition` is `attachment` (or `inline`), with RFC 6266 `filename*` encoding for non-ASCII names. Types a browser runs script in (HTML, SVG, XML) are always `attachment`; unknown types are `application/octet-stream`; everything but PDFs gets a `Content-Security-Policy` sandbox, so uploads served from the app's origin cannot run script.
- Content types come from a built-in table for common document, image and archive types (correct on alpine/distroless images without `/etc/mime.types`), then the system's table for the extension; anything else is `application/octet-stream`. Served content is never sniffed, so for names without a known extension (such as files stored by hash) pass `Options.ContentType`, for example the type recorded at upload. `X-Content-Type-Options: nosniff` is always sent.
- Missing files and directories get a 404 problem. `ServeFS` rejects paths that escape the FS.
- The server's `write_timeout` is lifted for the response, so slow clients can finish large downloads.

**Uploads**
- Bodies are streamed: memory stays flat whatever the file size. Each file goes to a temp file in `Dir`, and its SHA-256 is computed on the way.
- `MaxBytes` (default 32 MiB) replaces `server.max_body_bytes` for this request; the read deadline is lifted too.
- The form's other (non-file) fields are held in memory, so they have their own limits: `MaxFormBytes` (default 1 MiB, all fields together) and `MaxFormFields` (default 1000). Going over either is `ErrTooLarge` (413).
- `Accept` matches extensions and content types. A content type must match both by name and by sniffing the first 512 bytes; a generic sniff (octet-stream, zip, plain text) is enough for formats sniffing can't name, but not for images. HTML content is refused under any non-HTML name.
- Client file names are reduced to a safe base name (`../../x.pdf` → `x.pdf`).
- On any error, temp files already written are removed. On success, `MoveTo` (rename, or copy across filesystems) or `Remove` them.
- Non-multipart bodies (e.g. `PUT` with `application/octet-stream`) are received as one file, named from `Content-Disposition`.

## Helpers

`ContentType(name)`, `SafeName(name)`, `ServeContent(w, r, readSeeker, modTime, opts)` for generated content, `StreamFS`.
