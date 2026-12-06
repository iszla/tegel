# storage

Managed local directories for what the app writes itself: cover caches, upload inboxes, exports, generated files.

```go
st := storage.New(app)
covers := st.Dir("covers", storage.MaxAge(30*24*time.Hour))
inbox := st.Dir("inbox")

_, err := covers.Write(ctx, "ab/123.jpg", resized)   // atomic
files.ServeFS(w, r, covers.FS(), "ab/123.jpg", files.Options{Inline: true})
_ = covers.Touch("ab/123.jpg")                        // keep a popular cover from expiring
```

## Zero-config behaviour

- Directories live under `storage.root` (`./data`; generated services set `/data/files`, on their data volume), one per `Dir(name)`, and are created at start.
- **Atomic writes:** data goes to a temp file in the same directory, is fsynced, then renamed over the key. A crash or failing reader never leaves a partial file. In-flight temp files are hidden from `List`.
- **Confinement:** every operation goes through `os.Root`. Keys are slash-separated relative paths: `..`, absolute paths and symlinks pointing outside the directory are rejected. `FS()` can be taken while wiring; it reads through the directory opened at start, and fails before start and after stop.
- **Expiry:** directories with a max age lose files not modified for that long. A sweep runs every `cleanup_interval` (1h); `Cleanup(ctx)` runs one now.
- **Health:** the readiness check `storage` writes and removes a probe file in every directory, so a full or read-only volume takes the instance out of rotation.

## Configuration

| Key | Default |
|---|---|
| `storage.root` | `data` |
| `storage.cleanup_interval` | `1h` |
| `storage_<name>.path` | `<root>/<name>`; set it to put a directory on another volume |
| `storage_<name>.max_age` | from `storage.MaxAge`, else `0` (keep forever) |

## Not covered

Directories the user owns and the app only mutates (existing folders it indexes) aren't managed storage: use `os.OpenRoot` on them directly. An S3-compatible backend behind the same `Dir` methods is in the backlog.
