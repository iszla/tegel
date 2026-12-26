# 0031 — sse and ephemeral events: live updates for services of any size

**Status:** accepted · 2026-12-26 · amends ADR-0015

`live` (ADR-0015) was built for kits: many users, permissions per tenant, and events that are stored so that none is missed. Smaller services want pages without reloads just as much, but can't use it, for three reasons:

- **Some need only the connection.** Take a page about one running process: a usage figure every second and its log lines as they come. That is a flow of data for one reader, not a notification about a change. The service has its own sign-in and may use nothing else from tegel.
- **Some have no permissions.** Everybody who is signed in sees everything, but `live.New` needs `authz`.
- **Some changes aren't worth storing.** The progress of a job changes every second and is stale a second later. `Publish` writes each one to the database.

So such services write their own stream, and each gets the same hard parts right or wrong by itself: write deadlines, heartbeats, readers that stall, shutdown, sessions that end, reconnecting after an error.

## Decision

Two layers. A new module, `modules/sse`, owns the connection. `live` is built on it, and gains ephemeral events and a replaceable access check. Tenants stay part of `live`: in single mode everything belongs to `default`, so they cost a small service one line of wiring.

### `sse`: one connection

- **Standard library only.** No `core`, `tenant`, `auth` or `db`, so any Go service can use it.
- `s, err := sse.Open(w, r, sse.Options{…})` checks that the response can stream, sets the headers and takes over the server's deadlines. `s.Send(event, data)` writes one event as JSON, `s.Done()` closes when the stream is over, and `s.Close()` ends it.
- **It handles** a deadline per write (a reader that stalls is let go), heartbeats, a longest lifetime, and shutdown through a `Stopping` channel (`app.Stopping()` in a tegel service).
- **Rechecks access:** `Recheck func(ctx) bool` runs at an interval and ends the stream when it says no. A signed-out visitor then loses the stream within seconds, not at its longest lifetime.
- **Sending is safe from several goroutines,** since heartbeats and data come from different ones.
- **`Send` may carry data.** The rule that events are notifications belongs to `live`, where one event reaches many people. Here the handler has checked who is asking and writes to that one reader.
- **No topics, fan-out or replay.** A service that wants those wants `live`.

### `live.Emit`: events that aren't stored

```go
l.Publish(ctx, tx, topic, scope, event) // stored with the change, replayed after a lost connection
l.Emit(ctx, topic, scope, event)        // to whoever listens right now, then gone
```

- **A method of its own, not a flag on `Publish`.** The two promise different things. `Publish` takes the transaction that makes it safe; `Emit` has none, and is called after the commit.
- **The same checks:** the tenant in ctx, the topic's family at connect, the scope per event. The same rule too: `{type, id, version}`, never data. The page fetches through the API, which checks permissions.
- **No sequence number.** The message has no `id`, so it doesn't move the browser's `Last-Event-ID`.
- **Repeats are merged.** Emitted events wait per stream, outside the buffer for stored ones. One with the same topic, scope, type and id replaces the one waiting, and they are sent at most every 250 ms. A slow page gets the latest, and frequent progress can't push out stored events.
- **Families say so:** `live.Family{Prefix: "progress:", Ephemeral: true}`. `Emit` on another family is an error. A stream that resumes gets `resync` with the names of its ephemeral topics, after the replay. That keeps ADR-0015's promise: *you missed nothing, or you are told to reload*.
- **One instance only.** An emitted event reaches the streams of the instance that emitted it. A service with several instances uses `Publish`, or accepts that some pages learn of it later. Postgres `NOTIFY` can lift this later without changing the API.

### `live.Access`: who may listen

- `live.New` takes a small interface, `live.Access`, instead of `*authz.Authz`: is this user a member, and which scopes does a permission give.
- **`live.Grants(az)`** is `authz` as today, and what kits use.
- **`live.SignedIn(tenants)`** lets in everybody who is signed in, and startup fails unless the tenant mode is `single`. With more tenants it would let the users of one listen to another. It takes only the scopes `""` and `user:<id>`: any other is an error when publishing, not an event that nobody gets.
- Guests (ADR-0029) work as before under `Grants`. `SignedIn` refuses them.

### In the browser

- **`sse` ships the connection as one plain JavaScript module** with type declarations. It connects again after an error answer (where `EventSource` gives up), notices a stream that went silent, and lets go of the connection in a hidden tab, since a browser has six per address without HTTP/2.
- **Heartbeats become an event** (`beat`) instead of a comment, because `EventSource` doesn't show comments to the page. Clients that don't listen for it are not affected.
- **`live` ships the topics part on top of it,** also without a framework: merging the topics of a page, `since`, `resync`. The React hooks stay in the kits as source, because they belong to the screens.
- A service without a build step serves the files from the module (`embed`). For others the CLI copies them, as it does with migrations.

## Consequences

- `live.New(app, db, az)` becomes `live.New(app, db, live.Grants(az))`: a breaking change, so a minor release before v1. Every kit changes one line, and its browser client later.
- `live` still stores its events, so a service that only emits needs its tables too.
- Existing services change nothing until they choose to.

## Order

1. `sse` with its browser module, tested against a page like the one above: figures every second and log lines, in an example without `core`.
2. `live` on top of `sse`, with no change in behaviour except the heartbeat.
3. `Access`, then `Emit`.
4. The kits' browser client.

Step 1 is useful alone, and shows whether the split is right before `live` is touched.

## Considered

- **A flag on `Publish`:** callers would pass a transaction that does nothing, and could believe that an event is safe when it isn't.
- **Data in ephemeral events:** saves a request, but each event would have to be filtered per listener, which is the reason for ADR-0015's rule. A request per second for each open page is cheap at the size where it happens.
- **State that `live` computes per listener** (a function per topic, run with the listener's own access): keeps the rule and saves the request, but adds a second way to serve data beside the API. Can be added if the requests ever cost too much.
- **Making tenants optional in `live`:** single mode already makes them free, and code without a tenant is code that leaks when the second one comes.
- **`live` without a database when a service only emits:** two kinds of `live` to test and explain, for the sake of two tables.
- **One module for everything:** a service that wants only a connection would get the database, permissions and tenants with it.
- **Leaving it as it is:** the same hundred lines in every service, each missing something that another one has.
