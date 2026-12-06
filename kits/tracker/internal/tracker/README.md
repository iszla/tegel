# tracker (kit)

Work tracking: tasks nested to any depth (initiatives → epics → tasks → sub-tasks, or whatever types you define), projects with keys (`BE-42`), statuses mapped to four categories, progress rolled up through the tree, history, filters and search. It was copied into this service by `tegel add kit tracker` (or `tegel new --kit tracker`) and is this service's own code now. Change anything; there are no updates to merge.


## Where things are

| | |
|---|---|
| `internal/tracker/` | Go: types and statuses (`catalog.go`, `statuses.go`), projects (`projects.go`), the task tree (`tasks.go`), archiving (`archive.go`), filters and lists (`filter.go`), custom fields (`fields.go`), links (`links.go`), comments, watchers, labels and inbox notifications (`collab.go`), attachments (`attachments.go`), estimates and sizes (`estimates.go`), planning periods (`planning.go`), worklogs (`worklogs.go`), reports (`reports.go`), apps and remote links (`apps.go`, `remotelinks.go`), webhook payloads (`hooks.go`), view preferences (`prefs.go`), boards (`boards.go`), live events (`events.go`), members and project roles (`members.go`), the counter check (`reconcile.go`), the API (`api.go`), wiring (`tracker.go`) |
| `migrations/V<n>__tracker_init.sql` | the tables, numbered after this service's migrations |
| `web/src/tracker/` | the app (React), mounted at `/tracker` in `web/src/App.tsx`: task list with filter chips and your own columns, task detail, boards, command palette (Ctrl/Cmd+K), admin; `live.ts` holds the tab's one event stream. Styles: `tokens.css` (every colour, font and radius, light and dark; rebrand here), `ui.css` (components, scoped to `.t-app`), `tracker.css` (screens not yet moved to `ui.css`). The theme follows the system unless the user picks one in the sidebar. |

## The model

- **One task entity with a type.** Types have a level; a child's level is equal to or higher than its parent's, so an epic can't sit under a sub-task. Defaults: initiative 1, epic 2, task and bug 3, sub-task 4.
- **Every task has a project**; children may live in other projects (they default to the parent's). Keys are `PROJ-n`. A project's old keys keep resolving, and a task moved to another project keeps answering to its old key.
- **Statuses** are tenant-wide, each in a category: `todo`, `in_progress`, `blocked` or `done`. Reports and progress see categories; boards choose their own columns. Changing a status's category applies to its tasks from now on and writes no history.
- **Progress** of a task counts its descendants by project and category (`tracker_rollups`, kept by every write, checked hourly by the `tracker-reconcile` job). Descendants in projects the caller can't see show only as a `hidden` count, without points.
- **History** records every change with a per-tenant sequence; **intervals** record how long a task spent in each (category, project, estimate), which reports read.
- **Estimates** follow the project's scheme: `points` (a number; the default), `sizes` (a T-shirt size from the tenant's map, worth its value in points) or `none`. Progress adds points across projects whatever their scheme. Changing a size's value changes its tasks' estimates from now on, without history, like a status's category. Moving a task keeps its number in a points project, drops a size there, and drops both in a project without estimates. Leads set the scheme, admins the sizes (defaults XS 1, S 2, M 3, L 5, XL 8).
- **Archiving** a task archives its subtree: hidden from lists by default, out of its ancestors' progress, history kept.
- **Custom fields** belong to a project and may be limited to some types. Kinds: text, number, select, multi-select, date (`YYYY-MM-DD`), person, URL. A field in no group, or in an open group, is seen by everyone who sees the task; a **restricted field group**'s fields only by those given `tracker-field-viewer` (or any role with `tracker.field.view`) on `fieldgroup:<id>`. Fields the caller can't see don't exist for them: not on tasks, not in history, not settable, and filtering on them is refused. Moving a task to another project, or changing its type, drops values it no longer has a field for; history keeps them. Leads define fields, admins define field groups and who sees them.
- **Links:** blocks / blocked by, relates to, duplicates / duplicated by. Linking needs edit rights on the task and sight of the other one. A task's `blockers` counts the tasks blocking it that aren't done, in any project (an anonymous number, like the hidden count); boards show it as a hint, and it never changes a status. Links to tasks the caller can't see show only as a hidden count, and their history rows are left out.
- **Boards** belong to a project (its viewers see the board, its leads change it) and show a saved filter that may span projects. Each column holds one or more statuses; tasks in statuses with no column go to an extra column per category, so nothing disappears. Rows can be grouped by assignee, parent or type, and done tasks drop off after `doneDays` (default 14). Every project gets a board with one column per status. `GET /boards/{id}/view` returns the board, its cards (at most 2,000) and the live sequence it is current to.
- **Live updates** (`modules/live`): every task write publishes `task.changed` (id and version only) on `tasks` and `task:<id>`, scoped to the task's project, for the task, its ancestors and its old ancestors. Open boards refetch a changed card through their filter plus `{"field": "id"}`; the list and the task page reload. Status changes publish `statuses.changed`, board changes `board.changed` on `board:<id>`.
- **Comments** are markdown, with one level of replies. Authors edit their own; deleting (the author, or a lead) keeps the comment's place and replies. Commenting needs edit rights on the task.
- **Watchers:** the reporter, each assignee and everyone who comments watch a task; anyone who sees it can watch or stop.
- **Inbox** (`modules/inbox`, optional): mentions (in descriptions and comments), assignments, comments on watched tasks, and other changes to watched tasks (off until a user turns it on). Nobody is told about their own changes; recipients who can't see the project get nothing. Entries name the task as the reader may see it when they read it.
- **Attachments** (optional, `Deps.Attachments`, a `storage` directory): up to 25 MiB a file, stored under `<tenant>/<id>`. Uploading needs edit rights; authors delete their own, leads any. Raster images show inline; everything else downloads as `application/octet-stream`, so an uploaded HTML or SVG file can't run on the app's origin.
- **Labels:** lowercase words (`a-z`, digits, `. _ : / -`), at most 20 per task, filtered with `{"field": "label"}`.
- **Planning periods** ("engineering quarters"): tenant-wide, named, any length, back to back. Admins add one right before the first or after the last, and delete only the first or last, and only when no task targets it, so no gap ever opens. A task has at most one target period plus optional planned start and due dates (`YYYY-MM-DD`); a due date after the period's end is flagged (`late` in the plan), never refused. Changing a task's period writes history and starts a new interval; history rows and intervals carry the period. `GET /periods/{id}/plan` returns the period's tasks the caller can see, with committed and done points per project and an advisory **capacity**: the points the project first finished in up to three earlier periods, per day, times this period's days. The hourly `tracker-period-start` job records, once, which tasks target a period when it starts (`/periods/{id}/start`), for "planned vs. delivered".
- **Worklogs**, switched on per project by its leads: time per person, **epic** (any task of a planning type) and day, or on "no epic" in a project; no notes, one entry per person, epic and day, replaced by each write (0 minutes removes it). Logging needs edit rights in the project. Everyone sees their own week (`/worklogs/mine`) and an epic's total (`/tasks/{ref}/worklogs/total`); leads see everyone's time in their project (`/projects/{ref}/worklogs`). An epic's time moves with it to another project. The app's My week is an editable grid (`90m`, `1.5h`, `1h 30m`, `1:30`).
- **Reports** all come from intervals, over a filter (tasks the caller can't see are left out, archived ones kept): `POST /reports/flow` (tasks and points per category at the end of each UTC day, up to 366 days: cumulative flow and burnup; burnup uses the tasks as they are now), `/reports/completions` (tasks first done in a range, with cycle time from first leaving To do and lead time from creation: throughput too), `/reports/aging` (work in progress or blocked, oldest first) and `/reports/planned` (each recorded period's start record against where it stood at the end, plus work added and dropped). Worklogs: `GET /projects/{ref}/worklogs.csv` for leads (formula-looking cells are quoted). The app's Reports screen shows each with a line on how to read it, a table view and CSV.
- **Apps** are integrations, installed per tenant by admins from a manifest: an id (`github`), a name, a role (`tracker-viewer`, `tracker-member`, …: only tracker permissions, never owner) granted to the subject `app:<id>` on the whole tenant or on some projects, and only if the installer holds every permission of the role there themselves, and optionally a webhook URL with events. Installing returns the app's API token (bound to the tenant) and webhook secret, once; both can be rotated. Apps aren't members and aren't in `everyone`: they see only what their role allows, through the same API. Tasks they create have the reporter `app:<id>`. Uninstalling revokes the token, the grants, the webhook and the app's remote links.
- **Webhooks** (`modules/webhooks`, optional): `task.created`, `task.updated` (with the names of the changed fields) and `comment.created`, emitted inside the change's transaction, scoped to the task's project. A subscription's owner needs `webhooks.receive` on the project (every tracker role has it). Payloads leave custom field values out; fetch the task for those. When a webhook is turned off for failing, the app's installer is told in their inbox.
- **Remote links** show things outside the tracker on a task ("PR #42 · merged"), with a tone (`neutral`, `good`, `warning`, `bad`). Anyone who may edit the task can set their own (an app keeps its links up to date by URL); the owner or a lead removes them.
- **Descriptions** are markdown (`modules/markdown`): no raw HTML, `@[Name](user:id)` mentions, task keys become links for readers who can see them.

## The app

At `/tracker`. The list's filters live in the URL, so views can be shared; which columns and fields show on the list, cards and the task page is each user's choice, kept on the server per view (`/prefs/{view}`, JSON the app owns). `Ctrl/Cmd+K` jumps to a key, searches, or runs a command. Admin holds projects and their access (for leads), statuses and members (for admins). The first user with the `admin` role (`app users create <name> --role admin`) becomes the tenant's owner (`authz.WithBootstrapRole("admin")` in `main.go`).

## Who may do what

Access goes through `modules/authz`, with scopes `*` (the tenant) and `project:<id>`:

| Role (default) | Permissions |
|---|---|
| `tracker-viewer` | `tracker.task.view` |
| `tracker-member` | + `tracker.task.create`, `tracker.task.edit` |
| `tracker-lead` | + `tracker.project.manage` (keys, archiving, fields, who has which role on the project) |
| `tracker-field-viewer` | `tracker.field.view`, given on `fieldgroup:<id>` |
| `owner` (authz) | everything, including `tracker.project.create` and `tracker.admin` (statuses, members, field groups) |

The roles are created the first time a tenant uses the tracker, and only if missing, so edit them freely afterwards. A new project's creator becomes its lead; a public project also gives `group:everyone` the member role (making it private is removing that grant). Hidden projects and their tasks answer 404, never 403.

Users come from `People` (`tracker.LocalPeople(users)` for tegel's local users); implement its two methods for another user system.

## API

Under `/api/tracker` (see `/docs`): types, statuses, projects (+ `/key`, `/archive`, `/access`, `/fields`, `/estimates`), sizes, fields, field groups (+ `/access`), periods (+ `/plan`, `/start`), worklogs (+ `/mine`), reports, apps (+ `/token`, `/secret`, `/webhook/enable`, `/events`), remote links, boards (+ `/view`), tasks (+ `/links`, `/remote-links`, `/comments`, `/watchers`, `/watch`, `/labels`, `/attachments`), attachments, comments, labels, inbox (+ `/unread`, `/read`, `/prefs`) (`POST /tasks/query` takes a filter tree), task history, members, people search. Every handler uses the DTOs in `api.go`.

A filter is a tree: leaves `{"field": "...", "values": [...]}` (any value matches) on `project`, `type`, `status`, `category`, `assignee` (`""` is unassigned), `reporter`, `parent` (`""` is top level), `descendant_of`, `id`, `label`, `period` (`""` is no period), `field:<id>` (`""` matches empty) and `text` (every word must appear in the title or description, case-insensitively, with `LIKE`), combined with `{"op": "and" | "or" | "not", "children": [...]}`.

## Performance

`go test -run '^$' -bench . ./internal/tracker/` seeds a board of 2,000 cards and a project of 100,000 tasks (SQLite, temp file). On a laptop: the board view takes about 11 ms; a text search over all 100,000 tasks takes 45-100 ms (it scans `search_text` with `LIKE`, so it grows with the tenant's task count). Reports over all 100,000 tasks with 90 days of history: flow about 430 ms, completions about 400 ms, aging about 120 ms (`BenchmarkReports100k`). The app adds no client-side virtualisation library: cards off screen skip layout through `content-visibility`.

## Configuration

None of its own. It uses the `db`, `keyring` (seals webhook secrets), `webhooks` (`httpclient_webhooks.allow_private` to reach receivers on private addresses), `storage` (`storage_attachments.path` to put files on another volume), `inbox` (optional: without it, nobody is notified), `live` (optional: without it, nothing is pushed), `jobs` (optional: without it, run `Reconcile` yourself) and `openapi` sections of the modules it's wired with.
