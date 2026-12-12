# 0013 — tracker: a work-tracking kit with a generic task tree

**Status:** accepted · 2026-12-05 · changed 2026-12-12: the tracker is part of the `workspace` kit (ADR-0024). Its own frame, sign-in, members, inbox, search and theme are gone, and its pages moved from `/tracker` to `/app/tracker`. The rest below stands.

Teams plan in levels (initiative → epic → task → sub-task), but how deep they go differs per team. Jira gets in the way: a slow, clunky UI, a fixed hierarchy, and every field shown to everyone, including fields they have no access to. Trello is too flat. The `tracker` kit is the work tracker for that gap. It is opinionated about how product and engineering work together, and anything a client wants to change is source they own (ADR-0012).

## Model

- **One task entity.** A task has a **type** and children. Types are a tenant-wide list (name, icon, colour, **level**, "planning" flag). A child's level is equal to or deeper than its parent's: an Epic (2) can hold Tasks (3) and other Epics, but never sits under a Sub-task (4). There is no fixed depth. Cycles are refused.
- **Editing the hierarchy.** Changing a task's type, or raising or lowering a type's level, is checked against the parent and children it affects, and refused if it would break the level rule. A task nested under another of the same level (an Epic under an Epic) counts in rollups like any child, and the roadmap shows the top-most task of a planning type.
- **Every task belongs to a project.** Time is always counted against a project. A child may live in a different project from its parent (a cross-team epic), and new children default to the parent's project.
  - Moving a task to another project moves only that task; its children keep their projects.
  - Moving a task, or setting a parent in another project, requires edit rights on both projects.
  - Custom field values that the target project doesn't define are kept in history and dropped from the task.
- **Keys** are `<PROJECT>-<n>`, counted per project, and used for display, URLs and references written in markdown. Everything else (topics, links, group keys, history, the API's references) uses the task's internal id.
  - A project key, including every old key after a rename, is **reserved forever** within the tenant.
  - Aliases always resolve to the current key, so chains never form.
  - A task moved back to an earlier project gets a new number.
- **Statuses** are one tenant-wide list. Each status maps to one of four **categories**: To do, In progress, Blocked, Done. A task has exactly one status.
- **Boards** are saved filters plus columns. A board decides which statuses it shows: each column holds one or more statuses. A task whose status is not on the board lands in a fallback column for its category, so it never disappears. Any board can span several projects. Rows can be grouped by assignee, parent or type. Every project gets a default board.
- **Parents** have a status that people set by hand, and progress that is worked out from the whole subtree across all projects (done/total, points).
  - Marking a parent Done while descendants are open shows a warning but is allowed.
  - Archived tasks drop out of rollups.
  - **Tasks the viewer cannot see count only as an anonymous number** ("3 hidden"), never with points, titles or fields.
  - A visible child whose parent is hidden shows "hidden parent" in its breadcrumb, without the parent's id.
- **Links:** blocks / blocked by, relates to, duplicates. A "blocks" link shows a hint on the board and on the roadmap. It never changes a status by itself.
- **Fields:** a fixed core set, plus custom fields per project, optionally limited to some types. Kinds: text, number, select, multi-select, date, person, URL. Fields belong to **field groups**, and permission to see a field is granted per group. Each user picks which fields show on cards, lists and the detail view, saved per view. Fields the user cannot access are never rendered: not in the UI, the activity feed or webhooks, and filters or searches on them are refused. Empty fields are hidden by default.
- **Estimates:** each project picks none, points or sizes. Sizes map to numbers set per tenant, so rollups across projects still add up.
- **Worklogs**, switched on per project: person, epic, date, duration; no note. Time is reported per epic, not per task, because nobody needs to know that 45 minutes went to each of 15 tasks in one epic. Time on work outside any epic goes to "no epic" in its project. One entry per person, epic and day, edited in a week grid. Reports group them by the epic's project.
- **Planning periods** ("engineering quarters"): named, any length, set for the whole tenant, back to back with no overlap. A task gets at most one target period. Start and due dates are set in the period's planning view. A due date past the end of the period is flagged, not blocked. Capacity per project or group is advisory and based on throughput measured from history.
- **Content:** the description and comments are **markdown**, handled by `modules/markdown` (ADR-0019). A reference to a task the viewer can't see renders as plain text. Tasks also have watchers, labels and attachments (`storage`, `files`, `images`).
- **History:** an append-only change table (task, field, old, new, actor, time, per-tenant sequence). Each row also stores the task's category, project and period at the time of the change. History is the single source for the activity feed, inbox triggers, live events and webhooks. It belongs to the kit because its indexes serve the tracker. Security events (grants, app installs) also go to `audit`.
- **State intervals** (task, category, project, estimate, period, from, to) get a new row only when one of these values changes. Cumulative flow, cycle and lead time, throughput and burnup are all computed from intervals, so they agree with each other. Remapping a status to another category writes no history and leaves past intervals alone. Burnup for a subtree uses the **current** tree, and the UI says so. "Planned vs. delivered" uses which tasks were in the period when it started, recorded at that moment by a scheduled job.
- **Archiving only in v1.** Archived projects and tasks are hidden by default and keep their history. Hard delete (with erasure of text from history) comes later.
- **Default data per tenant:** types, statuses, categories and roles are created the first time a tenant uses the tracker, so tenants defined in config need no seeding step.

## Consistency and performance

- **Closure table** (ancestor, descendant, depth) for "descendant of" filters, moves and rollups.
- **Subtree counters** per (ancestor, project, category): task count and points. A viewer's progress is the sum over the projects they can see; hidden = total − visible. Boards read progress without recursive queries, and summing over a few projects per card fits the budget.
- **One lock per tenant.** Every write that touches the tree, the counters or history (create, move, status, estimate, archive, type or level change) takes the tenant's lock first: a row lock on Postgres, the `_txlock=immediate` transaction on SQLite. Counters are updated in a fixed order (deepest ancestor first), so they can't deadlock. The history sequence comes from a counter row per tenant, taken under the same lock.
- **Recompute and reconcile.** Remapping a category, changing the size map, changing a project's estimate scheme or archiving a subtree recomputes the affected counters in bulk. A scheduled reconcile job, plus an invariant test, checks that counters match the closure table.
- **Search** is `LIKE` on lowercased title and plain-text columns, so both databases behave the same. It has its own budget of **under 500 ms** at 100k tasks, measured by a benchmark.
- **Targets:** 100k tasks and 50 active users per tenant. Each interaction takes under 100 ms on the server. A board of 2,000 cards loads in about 100 ms on the server and renders in a virtualised list. A report over a year of intervals takes under 1 s. Postgres is the production target; SQLite is for development and small installs. These numbers are checked by benchmarks that run only when working on performance.

## Surfaces

- **Filters** are a JSON tree, built in the UI with chips: project, type, status or category, assignee, group, label, period, "descendant of", custom fields, text. The kit compiles them to portable SQL, using the closure table for subtrees. They always apply the viewer's `authz.Scopes` and refuse fields the viewer cannot access. Boards, lists, reports and saved views all use them. A typed text syntax comes in v2.
- **Reports** (all built from intervals): cumulative flow, burnup for any subtree, spread of cycle and lead time, throughput, planned against delivered per period, worklogs (CSV export), aging work in progress.
- **Speed is a requirement:** optimistic updates (TanStack Query), keyboard-first (command palette, shortcuts), one request per view (endpoints shaped for each view, which also return the current live sequence), and live updates over one SSE stream per tab (ADR-0015). Fully local-first sync is out of scope.
- **Live events carry only `{type, id, version}` and a server-side scope.** The client refetches changed items through the API, which checks permissions. `live` drops events whose scope the subscriber can't read (ADR-0015). Events are written in the same transaction as the change. A change to a hidden descendant still bumps its visible ancestors' versions; this only reveals that something below changed, which the hidden count already shows.

## Identity and access

- `People` (implemented by the service) answers only "who is this user": look up and search. A `UserPeople(users)` adapter covers `auth/local` and `auth/oidc` (ADR-0021).
- **Tenant membership**, groups, roles, grants per project, private projects and field groups use `modules/authz` (ADR-0014), and the kit uses them from its first milestone. The kit declares its permission names and its scopes (`project:<id>`, `*`). A public project is granted to the built-in `everyone` group, which means the tenant's members.
- The kit wires `authz.OnChange` to `live`, so changes to grants reach open streams. Neither module imports the other.
- View preferences belong to the kit, keyed by user id.

## Integrations

Integrations are **normal apps**, so we dogfood the same path a third party would take: a manifest (name, permissions, webhook events, callback URL); installed per tenant, which issues a tenant-bound token whose authz subject is `app:<id>`; written back through the public API; shown on tasks as **remote links** that the kit renders natively ("PR #42 · open · checks passing"). No iframes and no plugin JavaScript. Apps are not members of the tenant and are not in `everyone`; they only have what they are granted.

As built (2026-12-05): an admin installs an app from its manifest (id, name, a tracker role and the projects it gets it on, a webhook URL and events). Installing grants the role per project to `app:<id>`, subscribes the webhook (owner `app:<id>`) and issues a tenant-bound API token; the token and the signing secret are shown once, and both can be rotated. The webhook module checks the owner's `webhooks.receive` permission at delivery, so the tracker roles carry that permission instead of the module knowing about the kit; a task or comment in a project the app can't see never reaches it. Events are `task.created`, `task.updated` (with the changed fields) and `comment.created`, sequenced by the tenant's history counter. Remote links are upserted by owner and URL, so an app can repeat a write safely; owners and project leads can remove them. A webhook disabled after failing too long notifies the installer's inbox. `examples/tracker-app` is a stdlib-only app built this way.

- The public API accepts and returns markdown.
- Webhook payloads (ADR-0016) are built per subscription and contain only what the owner's grants allow.
- Inbox entries (ADR-0017) store references and are rendered when read, under the reader's current permissions.
- The app model lives in the kit, and its security parts (tenant-bound tokens, the `app:` subject) live in `auth` and `authz`. It moves to a module when a second kit needs it. OAuth authorization for apps waits for the OIDC server (ADR-0011).

v2 integrations, in this order: Jira importer (which also tests how complete the API is), then GitHub, Bitbucket and Slack. Each is a separate service under `examples/` or in its own repo.

## Considered

- **A fixed four-level hierarchy:** that is the Jira limitation users complain about.
- **Fully free nesting:** an Epic under a Sub-task makes rollups and the roadmap meaningless. Levels keep the order without fixing the depth.
- **Statuses per project:** boards spanning several projects need a shared vocabulary; categories alone are too coarse for team boards.
- **Transition rules and per-project schemes:** the Jira configuration overhead we are avoiding.
- **TipTap JSON as the stored format:** only the editor reads it, while the API, webhooks, search and the Jira importer all want markdown.
- **Counters per task subtree, without the project:** the number hidden from each viewer couldn't be worked out.
- **Rollups filtered per viewer through recursive queries:** exact, but too slow for a board of 2k cards.
- **Daily snapshots per task:** about 36 million rows per year per tenant; intervals hold the same information in about 500k rows.
- **Recording ancestry in history** so burnup follows the tree as it was: costly to store and query; showing the current tree, and saying so, is enough.
- **Live events with full payloads:** the payload would have to be filtered per subscriber, and a revoked grant would still receive data.
- **Role enforcement by level** (only product may create epics): we keep it a convention. Epics have an owner; nobody is blocked.
