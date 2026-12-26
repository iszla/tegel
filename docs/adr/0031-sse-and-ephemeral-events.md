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
- `s, err := sse.Open(w, r, sse.Options{…})` checks that the response can stream, sets the headers and takes over the server's write deadline.
- **Sending:** `s.Send(event, data)` writes one event as JSON. `s.SendMessage(sse.Message{ID, Event, Data})` also sets the message's id, which `live` needs for its sequence. `sse` gives the caller the `Last-Event-ID` of a reconnect; replaying is the caller's job.
- **Two ways to end,** because a browser reconnects after any ordinary close:
  - `s.Close()` ends the connection, and the browser connects again. The longest lifetime and shutdown do the same.
  - `s.End()` says that there is nothing more to come, with a last event `end`, and the browser stops. A page that uses `EventSource` directly must listen for `end` and close by itself.
- **It handles** a deadline per write (a reader that stalls is let go), heartbeats, a longest lifetime, and shutdown through a `Stopping` channel (`app.Stopping()` in a tegel service). `s.Done()` is closed when the stream is over.
- **Rechecks access:** `Recheck func(ctx) (bool, error)` runs every 30 seconds by default, and the stream ends when it says no. When the check itself fails, the stream stays open and the next check decides: closing would make every open page reconnect at once to a service already in trouble. The longest lifetime is the limit.
- **Sending is safe from several goroutines.** `Close` and `End` wait for a write in progress, and sending after them returns an error, so nothing writes to a response whose handler has returned.
- **`Send` may carry data.** The rule that events are notifications belongs to `live`, where one event reaches many people. Here the handler has checked who is asking and writes to that one reader.
- **No topics, fan-out or replay.** A service that wants those wants `live`.

### `auth.Recheck`: is this still the same person?

A session is read once per request, and a stream is one long request, so today nothing in tegel can notice a sign-out while a stream is open.

- `auth.Recheck(ctx) (bool, error)` fits `sse.Options.Recheck`. The `auth` middleware prepares it, so nobody passes an `*auth.Auth` around.
- **Sessions and API tokens** are read again from their store, without extending the session or marking the token as used. **Other schemes** aren't authenticated again, since Basic would verify the password each time.
- For every scheme it checks `Principal.Expires` and runs `CheckSubjects`. It says no if the session is gone or now belongs to somebody else.
- `live` uses it too. A user who signs out or is disabled loses the stream at the next check, instead of within the 15 minutes of ADR-0015.

### Ephemeral events in `live`

An **ephemeral** event is sent to whoever listens right now and never stored. A page that was disconnected doesn't get it afterwards.

```go
l.Publish(ctx, tx, topic, scope, event)      // stored with the change, then sent; replayed after a lost connection
l.PublishEphemeral(ctx, topic, scope, event) // only sent

l.Topics(
    live.Family{Prefix: "board:", ViewPermission: "task.view"},
    live.Family{Prefix: "progress:", Check: ownsJob, AllowEphemeral: true},
)
```

- **A method of its own, not a flag on `Publish`.** The two promise different things. `Publish` takes the transaction that makes it safe; `PublishEphemeral` has none, and is called after the commit.
- **The family must allow it.** A family is the rule for all topics with the same prefix. For `board:12` every event is stored, so after a lost connection `live` sends exactly what was missed. An ephemeral event leaves no trace, so `live` can't know whether `progress:7` missed one, and has to tell the page to fetch again. `AllowEphemeral` is how it knows which topics these are. `PublishEphemeral` on a family without it is an error, so no topic starts losing events by accident.
- **Both kinds may share a topic.** For an export, 41 % and 42 % are ephemeral, while "done" goes through `Publish`: it commits with the job's row and reaches every instance.
- **The same checks:** the tenant in ctx, the topic's family at connect, the scope per event. The same rule too: `{type, id, version}`, never data. The page fetches through the API, which checks permissions.
- **No sequence number.** The message has no `id`, so it doesn't move the browser's `Last-Event-ID`.
- **Repeats are merged.** Ephemeral events wait per stream, outside the buffer for stored ones. One with the same topic, scope, type and id replaces the one waiting, and they are sent at most every 250 ms. A slow page gets the latest, and frequent progress can't push out stored events.
- **At most 256 wait per stream.** Beyond that they are dropped, and the page gets `resync` for their topics.
- **`resync` can name topics:** `{"topics": […]}`; without a list it means everything, as today. Every connection that gives a position (`Last-Event-ID` or `since`) gets one for its topics that allow ephemeral events, after the replay. That includes a page's first connection, since the server can't tell it from a resumed one. It costs one extra fetch, and covers what happened between loading the data and connecting.
- **One instance only.** An ephemeral event reaches the streams of the instance that sent it. Pages on other instances don't get it and aren't told. So ADR-0015's promise, *you missed nothing, or you are told to reload*, holds for stored events everywhere, and for ephemeral ones only within an instance. Whatever a page must not miss goes through `Publish`. Postgres `NOTIFY` can lift this later without changing the API.

### `live.Access`: who may listen

- `live.New` takes a small interface, `live.Access`, instead of `*authz.Authz`: is this user a member, and which scopes does a permission give.
- **`live.Grants(az)`** is `authz` as today, and what kits use. `live` doesn't import `authz`, or every service with `live` would get its tables.
- **`live.SignedIn(tenants)`** lets in every user who is signed in, and startup fails unless the tenant mode is `single` (`tenant.Resolver` gets a method that tells the mode). With more tenants it would let the users of one listen to another. It takes only the scopes `""` and `user:<id>`: any other is an error when publishing, not an event that nobody gets.
- **Apps** (principals that aren't users) are refused by both, as today. A user's own API token works, since it acts as the user.
- Guests (ADR-0029) work as before under `Grants`. `SignedIn` refuses them.

### In the browser

- **`sse` ships the connection as one plain JavaScript module** with type declarations.
- **It reads the stream with `fetch`, not `EventSource`,** which hides the status of a refused request and gives up on it.
  - After 401, 403 or 404 it stops and calls `onRefused(status)`.
  - After anything else it connects again, waiting from 2 seconds up to 60.
  - It notices a stream that went silent. `fetch` shows comments, so heartbeats stay comments, and a response header gives their interval.
  - `EventSource` still works against the same stream, without these parts.
- **It lets go of the connection in a hidden tab,** since a browser has six per address without HTTP/2, and pages then hang without an error. `keepWhenHidden: true` turns this off.
- **`onReconnect` is called after every gap,** whatever the cause, because `sse` replays nothing. A page with log lines fetches the latest ones there.
- **`onLost` is called when the server can't be reached or went silent,** once for each interruption (added after v0.11.0). Without it a page goes on showing old figures as if they were current. A stream that is back at the first try is not a loss, nor is a hidden tab that let go.
- **`live` ships the topics part on top of it,** also without a framework: merging the topics of a page, `since`, `resync`. The React hooks stay in the kits as source, because they belong to the screens.

### The files in a service, and the CLI

- A service without a build step serves the browser files from the module (`embed`). For others the CLI copies them.
- **The copies belong to tegel.** Unlike migrations they change between versions, so each starts with its version and a hash of its content. A new command, `tegel sync`, adds missing migrations and updates browser files. A file that was edited is left alone, with a warning. `tegel migrations` stays as it is.
- **`live` in the catalog requires `auth` and `tenant`, not `authz`.** With `authz` chosen the CLI writes `live.Grants(az)`, otherwise `live.SignedIn(tenants)`. `inbox` still requires `authz`.

## Consequences

- `live.New(app, db, az)` becomes `live.New(app, db, live.Grants(az))`: a breaking change, so a minor release before v1. Every kit changes one line, and its browser client later.
- `live` streams now end soon after a sign-out, and each open stream costs a session or token lookup every 30 seconds.
- `live` still stores its events, so a service that only sends ephemeral ones needs its tables too.
- Existing services change nothing else until they choose to.

## Order

1. `sse` with its browser module, tested against a page like the one above: figures every second and log lines, in an example without `core`. It also covers a process that ends, a reader who is refused and a hidden tab.
2. `auth.Recheck`.
3. `live` on top of `sse`, with no change in behaviour except the rechecks.
4. `Access`, then ephemeral events.
5. The CLI: `tegel sync` and the catalog.
6. The kits' browser client.

Step 1 is useful alone, and shows whether the split is right before `live` is touched.

## Considered

- **A flag on `Publish`:** callers would pass a transaction that does nothing, and could believe that an event is safe when it isn't.
- **No `AllowEphemeral`, only the method:** after a reconnect `live` would have to stay silent, leaving a page at 43 %, or tell every page to reload everything, which makes the replay pointless.
- **Data in ephemeral events:** saves a request, but each event would have to be filtered per listener, which is the reason for ADR-0015's rule. A few requests per second for each open page are cheap at the size where it happens.
- **State that `live` computes per listener** (a function per topic, run with the listener's own access): keeps the rule and saves the request, but adds a second way to serve data beside the API. Can be added if the requests ever cost too much.
- **Postgres `NOTIFY` from the start:** work for a case that no service has yet.
- **`EventSource` with heartbeats as events:** the page would see the heartbeats, but still not why it was refused.
- **204 on reconnect instead of `end`:** the handler would have to remember which streams are over.
- **An npm package for the browser files:** no copies, but a registry, a second version number and another step in every release.
- **Making tenants optional in `live`:** single mode already makes them free, and code without a tenant is code that leaks when the second one comes.
- **`live` without a database when a service only sends ephemeral events:** two kinds of `live` to test and explain, for the sake of two tables.
- **One module for everything:** a service that wants only a connection would get the database, permissions and tenants with it.
- **Leaving it as it is:** the same hundred lines in every service, each missing something that another one has.
