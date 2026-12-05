# 0013 — tracker: a work-tracking kit with a generic task tree

**Status:** accepted · 2026-12-05

Teams plan in levels (initiative → epic → task → sub-task), but how deep they go differs per team. Jira gets in the way: a slow, clunky UI, a fixed hierarchy, and every field shown to everyone, including fields they have no access to. Trello is too flat. The `tracker` kit is the work tracker for that gap. It is opinionated about how product and engineering work together, and anything a client wants to change is source they own (ADR-0012).

## Model

- **One task entity.** A task has a **type** and children. Types are a tenant-wide list (name, icon, colour, **level**, "planning" flag). A child's level is equal to or deeper than its parent's: an Epic (2) can hold Tasks (3) and other Epics, but never sits under a Sub-task (4). There is no fixed depth. Cycles are refused.
- **Editing the hierarchy.** Changing a task's type, or raising or lowering a type's level, is checked against the parent and children it affects, and refused if it would break the level rule. Re-parenting is serialised per tenant with a row lock, so concurrent moves can't create a cycle. A task nested under another of the same level (an Epic under an Epic) counts in rollups like any child, and the roadmap shows the top-most task of a planning type.
- **Every task belongs to a project.** Time is always counted against a project. A child may live in a different project from its parent (a cross-team epic), and new children default to the parent's project. Moving a task to another project moves only that task; its children keep their projects.
- **Keys** are `<PROJECT>-<n>`, counted per project. They are only for display and URLs. Everything internal (topics, links, group keys, history, the API's references) uses the task's internal id. When a task moves or its project key is renamed, every old key stays as an alias that resolves to the current key, so chains of aliases never form.
- **Statuses** are one tenant-wide list. Each status maps to one of four **categories**: To do, In progress, Blocked, Done. A task has exactly one status.
- **Boards** are saved filters plus columns. A board decides which statuses it shows: each column holds one or more statuses. A task whose status is not on the board lands in a fallback column for its category, so it never disappears. Any board can span several projects. Rows can be grouped by assignee, parent or type. Every project gets a default board.
- **Parents** have a status that people set by hand, and progress that is worked out from the whole subtree across all projects (done/total, points). Marking a parent Done while descendants are open shows a warning but is allowed. Archived tasks drop out of rollups. **Tasks the viewer cannot see count only as anonymous numbers** ("3 hidden · 8 pts"), with no titles or fields. This keeps rollups the same for every viewer and lets them be precomputed.
- **Links:** blocks / blocked by, relates to, duplicates. A "blocks" link shows a hint on the board and on the roadmap. It never changes a status by itself.
- **Fields:** a fixed core set, plus custom fields per project, optionally limited to some types. Kinds: text, number, select, multi-select, date, person, URL. Fields belong to **field groups**, and permission to see a field is granted per group. Each user picks which fields show on cards, lists and the detail view, saved per view. Fields the user cannot access are never rendered, and filters or searches on them are refused. Empty fields are hidden by default.
- **Estimates:** each project picks none, points or sizes. Sizes map to numbers set per tenant, so rollups across projects still add up.
- **Worklogs**, switched on per project: person, task, date, duration, note. Reports group them by the task's project.
- **Planning periods** ("engineering quarters"): named, any length, set for the whole tenant, back to back with no overlap. A task gets at most one target period. Start and due dates are set in the period's planning view. A due date past the end of the period is flagged, not blocked. Capacity per project or group is advisory and based on throughput measured from history.
- **Content:** the description and comments are **markdown**, handled by `modules/markdown` (ADR-0019). Tasks also have watchers, labels and attachments (`storage`, `files`, `images`).
- **History:** an append-only change table (task, field, old, new, actor, time, per-tenant sequence). Every row also stores the task's **category, project and period at the time of the change**, so later remapping a status, moving a task or editing a period never rewrites past reports. History is the single source for reports, the activity feed, inbox triggers, live events and webhooks. It belongs to the kit because its indexes serve tracker reports. Security events (grants, app installs) also go to `audit`.
- **Archiving, not deleting.** Archived projects and tasks are hidden by default and keep their history. Hard delete is an admin action and leaves a tombstone in history.

## Performance design

- **Closure table** (ancestor, descendant, depth) for "descendant of" filters, moves and rollups. It is updated in the same transaction as the re-parent.
- **Subtree counters** per task (counts and points per category, plus counts that are hidden or archived), kept up to date on writes. Boards read progress without recursive queries.
- **Daily snapshots** per task, written by a `jobs` queue task (ADR-0018), are what reports read, not raw history. This works on both SQLite and Postgres, with no `generate_series`. "Planned vs. delivered" compares against a snapshot taken when the period starts.
- **Search** is `LIKE` on title and the plain text of the body. At 100k tasks that is a scan, and we accept it within the budget, measured by a benchmark.
- **Targets:** 100k tasks and 50 active users per tenant. A board of 2,000 cards loads in about 100 ms; a report over a year of history in under 1 s. Postgres is the production target; SQLite is for development and small installs. These numbers are checked by benchmarks that run only when working on performance.

## Surfaces

- **Filters** are a JSON tree, built in the UI with chips: project, type, status or category, assignee, group, label, period, "descendant of", custom fields, text. The kit compiles them to portable SQL, using the closure table for subtrees. They always apply the viewer's `authz.Scopes` and refuse fields the viewer cannot access. Boards, lists, reports and saved views all use them. A typed text syntax comes in v2.
- **Reports** (all built from history and snapshots): cumulative flow, burnup for any subtree, spread of cycle and lead time, throughput, planned against delivered per period, worklogs (CSV export), aging work in progress.
- **Speed is a requirement:** under 100 ms per interaction, optimistic updates (TanStack Query), keyboard-first (command palette, shortcuts), one request per view (endpoints shaped for each view, which also return the current live sequence), and live updates over one SSE stream per tab (ADR-0015). Fully local-first sync is out of scope.
- **Live events carry only `{type, id, version}` and a server-side scope.** The client refetches changed items through the API, which checks permissions. `live` drops events whose scope the subscriber can't read (ADR-0015). Events are published after commit, through the outbox.

## Identity and access

- `People` (implemented by the service) answers only "who is this user": look up and search. A `LocalPeople(users)` adapter covers `auth/local`.
- Groups, roles, grants per project, private projects and field groups use `modules/authz` (ADR-0014), and the kit uses them from its first milestone. The kit declares its permission names and its scopes (`project:<id>`, `*`). A public project is granted to the built-in `everyone` group.
- View preferences belong to the kit, keyed by user id.

## Integrations

Integrations are **normal apps**, so we dogfood the same path a third party would take: a manifest (name, permissions, webhook events, callback URL); installed per tenant, which issues a token whose authz subject is `app:<id>`; written back through the public API; shown on tasks as **remote links** that the kit renders natively ("PR #42 · open · checks passing"). No iframes and no plugin JavaScript.

- The public API accepts and returns markdown.
- Webhook payloads (ADR-0016) contain only what the app's grants allow.
- Inbox entries (ADR-0017) store references and are rendered when read, under the reader's current permissions.
- The app model starts in the kit; its security parts (tokens, the `app:` subject) live in `auth` and `authz` from the start. It moves to `modules/apps` once the tracker has proved it. OAuth authorization for apps waits for the OIDC server (ADR-0011).

v2 integrations, in this order: Jira importer (which also tests how complete the API is), then GitHub, Bitbucket and Slack. Each is a separate service under `examples/` or in its own repo.

## Considered

- **A fixed four-level hierarchy:** that is the Jira limitation users complain about.
- **Fully free nesting:** an Epic under a Sub-task makes rollups and the roadmap meaningless. Levels keep the order without fixing the depth.
- **Statuses per project:** boards spanning several projects need a shared vocabulary; categories alone are too coarse for team boards.
- **Transition rules and per-project schemes:** the Jira configuration overhead we are avoiding.
- **TipTap JSON as the stored format:** only the editor reads it, while the API, webhooks, search and the Jira importer all want markdown.
- **Rollups filtered per viewer:** exact, but they differ per user, so they can't be precomputed and boards get slow.
- **Live events with full payloads:** the payload would have to be filtered per subscriber, and a revoked grant would still receive data.
- **Recursive CTEs computed on read:** simple, but too slow for a board of 2k cards that shows subtree progress.
- **Role enforcement by level** (only product may create epics): we keep it a convention. Epics have an owner; nobody is blocked.
