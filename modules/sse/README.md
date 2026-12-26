# sse

A server-sent event stream to one reader, and the browser's end of it (ADR-0031). Only the standard library, so any Go service can use it. For topics, many listeners and replay, use [`live`](../live).

```go
mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
    // Check who is asking first, as for any other route.
    s, err := sse.Open(w, r, sse.Options{Stopping: app.Stopping(), Recheck: stillSignedIn})
    if err != nil {
        http.Error(w, "streaming unsupported", http.StatusInternalServerError)
        return
    }
    defer s.Close()
    for {
        select {
        case <-s.Done(): // the reader left, was signed out, the service stops…
            return
        case u, ok := <-usage:
            if !ok {
                _ = s.End() // nothing more to come
                return
            }
            _ = s.Send("usage", u) // as JSON; after an error Done is closed
        }
    }
})
mux.Handle("GET /browser/", http.FileServerFS(sse.Browser))
```

```js
import { open } from "/browser/sse.js";

const stream = open("/status", {
  on: { usage: (u) => show(u) },
  onReconnect: () => refresh(),           // something may have been missed
  onLost: () => showOffline(),            // what the page shows may be old
  onRefused: (status) => location.assign("/login"),
  onEnd: () => showFinished(),
});
```

[`examples/process`](../../examples/process) is a complete page: figures every second and log lines that survive a lost connection.

## The server

- **`Close` or `End`:** a browser connects again after `Close`, a lifetime that ran out and a shutdown. `End` says that there is nothing more to come. The name `end` is reserved for it.
- **`defer s.Close()`** is needed: nothing may write to the response after the handler has returned. Sending later returns `ErrClosed`.
- **Going on where it stopped:** give messages an ID with `SendMessage`. When the browser connects again, `LastEventID` has the last one it got. Sending what was missed is up to the handler. The ID comes from the client, so check it.
- **`Recheck`** runs at an interval and closes the stream when it says no. The browser then connects again and gets the answer that a signed-out visitor gets. If the check fails, the stream stays open until the next one.
- **Middleware** that wraps the `http.ResponseWriter` must have `Unwrap`, or `Open` returns `ErrUnsupported`. Compression must skip `text/event-stream`, and a proxy must not buffer it (`X-Accel-Buffering: no` is set).

| Option | Default | |
|---|---|---|
| `Heartbeat` | 25s | how often a comment is sent |
| `WriteTimeout` | 10s | longest a write may take; a reader that stalls is let go |
| `Lifetime` | 15m | then the browser connects again |
| `Retry` | 2s | how long the browser waits before that |
| `Stopping` | none | closes the stream at shutdown |
| `Recheck`, `RecheckEvery` | none, 30s | whether the reader may still listen |
| `RecheckFailed` | none | told when a check fails, for a log |

## The browser

- **Connects again** by itself, after 2 seconds at first and up to a minute while it fails. After 401, 403 or 404 it stops and calls `onRefused`.
- **Tells when contact is lost:** `onLost` is called once, when the server can't be reached or went silent, and `onReconnect` when it is back (`onOpen` if it was never connected). A stream that is back at the first try, such as after its lifetime, is not a loss, and neither is a hidden tab.
- **Notices silence:** no heartbeat for two and a half intervals means that the connection is dead.
- **Lets go in a hidden tab** after five seconds, and connects when the tab is seen. A browser without HTTP/2 has six connections to an address, so more open tabs than that would stop pages from loading. `keepWhenHidden: true` turns it off.
- **For a frontend that is built,** `tegel sync` copies `sse.js` and its types to `web/src/tegel/` and keeps them up to date. In other services, copy them yourself.
- **`EventSource` works too,** without these parts. Listen for `end` and close it there, or it connects again.

The browser tests run in Node through `go test`, and are skipped without it (except with `CI` set).
