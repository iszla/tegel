# 0017 — inbox: in-app notifications

**Status:** accepted · 2026-12-05

The tracker kit (ADR-0013) notifies people about mentions, assignments and changes to tasks they watch, without email in v1 (`mail` is in the backlog) and without page reloads. Storing and delivering notifications is generic. Who gets notified about what is domain logic.

## Decision

A new module, `modules/inbox`.

- **Kit vs. module:** the consumer decides recipients and content. It calls `inbox.Notify(ctx, tx, recipients, kind, ref, groupKey)` inside its transaction, and the module stores, lists and delivers.
- **References, not content.** A notification stores a reference (for example `task:<id>`, `comment:<id>`) and a kind, not a title or excerpt. When the inbox is listed, the consumer's resolver turns references into display data under the **reader's current permissions**. Items the reader can no longer see render as "no longer available". Mentioning someone who can't see a project never reveals its title.
- **Storage:** recipient user id, kind, reference, group key, created, read_at. The API covers listing with paging and a filter on read or unread, marking read (one or all), and the unread count. Old notifications are deleted by a scheduled `jobs` task (default 90 days).
- **Live:** after commit, every notification publishes `{type: "inbox", id}` to `live` on `user:<id>` (ADR-0015), so the badge and list update without reloading. A `resync` makes the client fetch the list again.
- **Grouping:** the consumer passes a group key built from internal ids (`task:<id>`). Unread notifications with the same key collapse into one entry with a count, so ten edits don't produce ten notifications.
- **Preferences** per user and kind (on or off), stored by the module. The consumer declares the kinds it has.
- **Later channels:** the delivery interface leaves room for `mail` and other channels without changing callers. Those channels resolve content the same way, under the recipient's permissions.
- Every table is tenant-aware and carries `tenant_id`; SQL is portable.

## Considered

- **Keeping it in the tracker kit:** every kit with collaboration would build its own badge, its own read state and its own preferences.
- **Storing rendered content:** this leaks titles to people who lack access, or later lose it.
- **Computing the inbox from history on read:** this can't work across kits and makes the unread count expensive.
