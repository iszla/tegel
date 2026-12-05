# 0017 — inbox: in-app notifications

**Status:** accepted · 2026-12-05

The tracker kit (ADR-0013) notifies people about mentions, assignments and changes to tasks they watch, without email in v1 (`mail` is in the backlog) and without page reloads. Storing and delivering notifications is generic. Who gets notified about what is domain logic.

## Decision

A new module, `modules/inbox`.

- **Kit vs. module:** the consumer decides recipients and content. It calls `inbox.Notify(ctx, tx, recipients, kind, ref, scope, groupKey)` inside its transaction, and the module stores, lists and delivers.
- **Recipients are checked when notified.** A recipient who can't read `scope` (`authz.For`) is dropped, so a mention in a project someone can't see never shows up as a notification or a badge.
- **References, not content.** A notification stores a reference (for example `task:<id>`, `comment:<id>`) and a kind, not a title or excerpt. When the inbox is listed, the consumer's **batched** resolver (`func(ctx, refs []Ref) map[Ref]Item`) turns references into display data under the reader's current permissions. Items the reader lost access to since then render as "no longer available".
- **Storage:** recipient user id, kind, reference, scope, group key, created, read_at. The API covers listing with paging and a filter on read or unread, marking read (one or all), and the unread count. Old notifications are deleted by a schedule (default 90 days).
- **Live:** every notification publishes `{type: "inbox", id}` to `live` on `user:<id>`, with the scope `user:<id>` (ADR-0015), inside the same transaction. The badge and list update without reloading. A `resync` makes the client fetch the list again.
- **Grouping:** the consumer passes a group key built from internal ids (`task:<id>`). Unread notifications with the same key collapse into one entry with a count, so ten edits don't produce ten notifications.
- **Preferences** per user and kind (on or off), stored by the module. The consumer declares the kinds it has.
- **Other channels** (`mail`) come later. No delivery abstraction is built until the second channel exists.
- Every table is tenant-aware and carries `tenant_id`; SQL is portable.

## Considered

- **Keeping it in the tracker kit:** every kit with collaboration would build its own badge, its own read state and its own preferences.
- **Storing rendered content:** this leaks titles to people who lack access, or later lose it.
- **Computing the inbox from history on read:** this can't work across kits and makes the unread count expensive.
