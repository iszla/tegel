# live

Server-sent event streams by topic, for updating views without reloads (ADR-0015). Events are notifications (`{type, id, version}`), never data: the browser refetches through its API, which checks permissions.

```go
l := live.New(app, db, live.Grants(az))
az.OnChange(l.Invalidate) // grant changes reach open streams at once

// Each consumer registers the topics it publishes on, in its constructor:
l.Topics(
    live.Family{Prefix: "board:", ViewPermission: "tracker.task.view"},                        // board:<id>
    live.Family{Prefix: "admin", Check: isAdmin, ViewPermission: "tracker.task.view"},          // exactly "admin"
    live.Family{Prefix: "retro:", Guests: true, Check: memberOrOwnGuest},                      // guests too
)

// Inside the transaction that makes the change:
l.Publish(ctx, tx, "board:"+boardID, "project:"+projectID, live.Event{Type: "task.updated", ID: taskID, Version: v})

// With a view's data, so the client connects without a gap:
seq, _ := l.Seq(ctx)
```

In the browser, `browser/live.js` keeps one stream for the whole page and follows the topics that its parts need:

```js
import { live } from "./live.js"; // needs sse.js of modules/sse beside it

const page = live("/live", { onRefused: (status) => location.reload() });
const stop = page.listen({
  topics: ["board:1", "user:42"],
  since: seq,                        // from the view's data; without it onResync is called once connected
  onEvent: (e) => refetch(e.id),
  onResync: () => refetchEverything(),
});
```

A service without a frontend build serves the two files:

```go
r.Handle("/browser/sse.js", http.FileServerFS(sse.Browser))
r.Handle("/browser/live.js", http.FileServerFS(live.Browser))
```

In a service with one, `tegel sync` copies them to `web/src/tegel/` and keeps them up to date. `onOpen`, `onReconnect`, `onLost` and `keepWhenHidden` work as in [`sse`](../sse). Without the files, `new EventSource("/live?topics=board:1,user:42&since=" + seq)` works too.

## Who may listen

- **`live.Grants(az)`**: the tenant's members, and guests. Which scopes they see comes from `authz`.
- **`live.SignedIn(tenants)`**: every signed-in user, for a service without permissions: `live.New(app, db, live.SignedIn(tenants))`, with no `authz` at all, nor its tables. It needs tenant mode `single`, or startup fails. Events can have the scopes `""` and `user:<id>`; publishing with another is an error, since nobody would get it.
- Apps are refused by both. A user's own API token works.

## Ephemeral events

Progress that changes every second isn't worth a database write each time. An **ephemeral** event is only sent to whoever listens right now:

```go
l.Topics(live.Family{Prefix: "progress:", Check: ownsJob, AllowEphemeral: true})

l.PublishEphemeral(ctx, "progress:"+jobID, "", live.Event{Type: "progress", ID: jobID}) // after the commit
l.Publish(ctx, tx, "progress:"+jobID, "", live.Event{Type: "done", ID: jobID})          // with the change
```

- **A family is the rule for all topics with its prefix.** With `AllowEphemeral` its topics can have both kinds. Without it `PublishEphemeral` is an error.
- **What the flag costs:** nobody knows if a page missed an ephemeral event, so a page that connects with a position gets `resync` with those topics, and fetches their data again.
- **Only this instance's streams** get the event. Pages on other instances neither get it nor are told. What a page must not miss, such as "done", goes through `Publish`.
- **Merged:** each stream sends them at most every 250 ms, and only the latest with the same topic, scope, type and id. If more than 256 different ones wait, they are dropped and the page gets `resync` for their topics.

## How it works

- **Publish** inserts into `tegel_live_events` inside the caller's transaction, with a per-tenant sequence from `tegel_live_seq`. Rolled back changes publish nothing; nothing is seen before commit. Both tables come from `live.Migrations` (`migrations/V1__live_init.sql`), which `tegel` copies into the service's `migrations/`; the module checks them at start.
- **Every serving instance polls** the table (`poll`) for the tenants it has streams for, so every instance sees every event, on SQLite and Postgres alike. CLI commands that start hooks can `Publish` but don't poll or prune.
- **Topic families.** A topic belongs to the first registered `Family` it matches (`"tasks"` exactly, or `"task:"` as a prefix). `user:<id>` is built in, for that user only. Unregistered topics are refused.
- **Two checks.** At connect, each topic goes through its family's `Check` (nil: any signed-in user); topics that fail are dropped, and a stream with none left is refused (403). Per event, the scope decides: `""` reaches every subscriber, `user:<id>` only that user, anything else users with the family's `ViewPermission` on it (`authz.Scopes`; no permission: never). Scopes are cached per stream until `Invalidate` or `scope_ttl`.
- **Tenants:** a stream only ever sees its tenant's events.
- **Guests** (ADR-0029): a guest gets a stream in the tenant of its resource, for families with `Guests: true` (and `user:<own id>`) only. Such a family needs a `Check`, which must accept only the guest's own resource (`p.GuestOf(tenant, topic)`); without one, startup fails. A guest gets events scoped `""` or to its own `user:<id>`, never wider scopes.
- **Resume:** the first message (`event: ready`) carries the current sequence as its id. A reconnect with `Last-Event-ID` (or `?since=`) replays what it missed; if any of it was pruned (older than `window`), or the id is beyond the tenant's latest sequence, it gets `event: resync` and should reload its data. An id from `Seq` that this instance hasn't polled up to yet is fine: the stream skips the events the client already has.
- **The connection** is [`sse`](../sse)'s: a client that stops reading is let go after `write_timeout`, heartbeats keep it open, it ends after `max_stream` (the client reconnects and is authenticated again) and at shutdown. Every response-writer wrapper must have `Unwrap`; core's access log and telemetry do.
- **Signing out** ends the user's streams within `recheck` (`auth.Recheck`). So do a revoked token and a user that `CheckSubjects` rejects.
- Messages: `id: <seq>` (not on ephemeral ones) and `data: {"topic", "type", "id", "version"}`. `resync` has `data: {"topics": […]}`; without topics it means everything.

## Configuration (`live` section)

| Key | Default | |
|---|---|---|
| `path` | `/live` | where streams are served |
| `poll` | `250ms` | how often each instance reads new events |
| `window` | `5m` | how long events stay for replay; pruned each minute |
| `max_stream` | `15m` | a stream's lifetime |
| `heartbeat` | `25s` | keep-alive comment interval |
| `write_timeout` | `10s` | longest a single write may block; a stalled client's stream ends |
| `recheck` | `30s` | how often a stream checks that its user is still signed in |
| `scope_ttl` | `60s` | how long scopes are trusted without `Invalidate` |
| `max_streams_per_user` | `10` | per user and instance (429 beyond) |

Errors: 404 without a tenant, 401 without a user, 400 without topics (or more than 50), 403 when no topic is allowed.

Behind a proxy, don't buffer `text/event-stream` (the stream sets `X-Accel-Buffering: no`; Caddy streams it as is). Any compression middleware must skip it.
