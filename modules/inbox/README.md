# inbox

In-app notifications (ADR-0017). Consumers decide who is notified about what; the inbox stores, groups, checks, lists and pushes them. A notification holds a reference (`task:<id>`) and a kind, never content: titles come from the consumer's resolver when the inbox is read, under the reader's current permissions.

```go
ib := inbox.New(app, db, az, inbox.WithLive(lv)) // without WithLive nothing is pushed

// Each consumer declares its kinds and resolves its references, in its constructor:
ib.Kinds(
    inbox.Kind{ID: "tracker.mention", Name: "Mentions"},
    inbox.Kind{ID: "tracker.watched", Name: "Changes to watched tasks", Off: true}, // off until a user turns it on
)
ib.Source("task:", func(ctx context.Context, refs []string) (map[string]inbox.Item, error) {
    // One query for every ref; leave out what the reader in ctx can't see.
})

// Inside the transaction that makes the change:
ib.Notify(ctx, tx, inbox.Notification{
    Recipients: []string{"anna", "bert"}, Kind: "tracker.mention", Ref: "task:" + id,
    Perm: "tracker.task.view", Scope: "project:" + projectID, // checked per recipient
    Group: "task:" + id, Actor: "olle",
})

// For the signed-in reader in ctx:
page, _ := ib.List(ctx, inbox.ListOptions{Unread: true, Limit: 20, After: cursor})
n, _ := ib.Unread(ctx)
ib.MarkRead(ctx, id); ib.MarkAllRead(ctx)
prefs, _ := ib.Prefs(ctx); ib.SetPref(ctx, "tracker.watched", true)
```

The module has no HTTP API of its own: expose it through your API's DTOs (the workspace kit serves `/api/workspace/inbox`).

## How it works

- **Checked when notified.** A recipient who turned the kind off, or lacks `Perm` on `Scope` (`authz.In(tx).For`), gets nothing: no entry, no badge. Recipients are de-duplicated; ones who aren't members of the tenant have no permissions and are dropped. Preferences and permissions are read through the caller's `tx`, never the pool, so `Notify` needs no second connection while your transaction holds one, and it sees what that transaction already changed.
- **References resolved when read.** `List` calls each source's resolver once per page with all its references. References no resolver returns (the reader lost access, the task is gone, no source for the prefix) list with `Available: false` and an empty item.
- **Grouping.** Unread notifications with the same `Group` collapse into one entry: its count goes up and it shows the latest kind, ref and actor. Once read, the next one starts a new entry. An empty `Group` never collapses.
- **Live.** With `WithLive`, every entry written publishes `{type: "inbox", id}` on `user:<id>` (scope `user:<id>`), in the same transaction. Rolled back notifications push nothing.
- **Paging:** newest first by last update; `Next` is an opaque cursor for `After`. `Unread` counts all unread entries.
- **Tables** `tegel_inbox` and `tegel_inbox_prefs` come from `inbox.Migrations` (`migrations/V1__inbox_init.sql`), which `tegel` copies into the service's `migrations/`; the module checks them at start. Every row carries `tenant_id`. Entries not updated within `retention` are deleted hourly (`Prune`), in every tenant.

## Configuration (`inbox` section)

| Key | Default | |
|---|---|---|
| `retention` | `2160h` (90 days) | how long entries stay after their last update |

Errors: `ErrInvalid` (unknown kind, missing ref/perm/scope, bad cursor), `ErrNotFound` (marking someone else's or a missing entry), `ErrNoUser` (reading without a signed-in user).
