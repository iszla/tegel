# Changelog

## v0.14.0 — 2026-12-29

- `modules/ui`: pages in `AppShell` get up to 96rem wide, where they got 76rem, and with the menu at the side they start at the left, in line with the search. Under a menu across the top they are still in the middle. `--ui-page` in `theme.css` sets another width, and `.ui-shell-main { margin-inline: auto; }` in a service's own CSS centres them again.
- `modules/ui`: `data-full-width` lets a page, or one part of a `ui-stack`, use all of the window.
- **Kits:** the tracker's boards, roadmap and planning, and the CRM's deal board, use all of the window. Services that already have a kit own their copy: add `data-full-width` to the outermost `ui-stack` of those pages.

## v0.13.0 — 2026-12-27

- **The kits' screens are Svelte 5** on the components of `modules/ui`, in place of React: workspace, customers, crm, tracker and blog. They look and work alike, follow `theme.css`, and have a dark theme. Posts of the blog have addresses of their own, publishing or previewing one saves it first, and leaving unsaved changes asks. Services that already have a kit own their copy and keep it as it is.
- **`tegel new`** makes the frontend with Svelte 5 and the components of `modules/ui`: a frame with a menu, a first page, the list of pages, `theme.css` and a test (`task web:test`). Kits' screens are wired into `web/src/main.ts`. `i18n` no longer sets up Lingui in a service without the workspace kit, which brings it.
- **breaking** `tegel add kit` refuses a kit with screens in a service whose frontend isn't Svelte, and says why.
- `modules/ui`: `Board` (columns with cards to drag, rows across them), `Panel` (more about something, beside the page), `Timeline`, `Inbox` (the bell), `List`, `SubNav`, `Aside`, `Facts` and `Details`, and the class `ui-prose` for written text. Buttons show when they are on (`aria-pressed`), a page in the menu can be current only at its own address (`exact`), and keyboard shortcuts work beside an open `Panel` and after a press on a checkbox.
- **`modules/ui`: a router** on the browser's Navigation API. `Router` has the service's pages, `Pages` shows the one at the address, and links are plain `<a href>`. A tab can be part of the address (`/books/:id/:tab?`) without starting the page anew. Back returns to where the page was scrolled to, and a page with unsaved changes can ask before it is left. An address without a page says so. `fake-navigation.ts` stands in for the browser in tests.
- `modules/messaging`: stopping the app waits until the message router has finished. Before, the router could still be at work, and log, for a moment after the app had stopped.

## v0.12.0 — 2026-12-26

- **`modules/webhooks/signature`** (new): checks and makes the signatures of webhooks, for services that receive them. It needs no other module.
- **breaking** `modules/webhooks`: `Verify`, `Sign`, `ErrSignature` and the `Header…` names are in `modules/webhooks/signature` (`ErrSignature` is `signature.ErrInvalid`). `webhooks.AuthzAccess(az, "x")` is `az.SubjectCan("x")`. The module no longer brings authz and audit with it.
- `modules/authz`: `WithAudit` takes anything with `RecordChange`, which `*audit.Log` has, so authz no longer brings audit with it. Code that passes an `*audit.Log` stays as it is, but upgrade both modules together.
- `modules/audit`: events of the same millisecond are listed in the order they were recorded. They came in random order.
- `core`: `core.Version()` is the service's version, for showing it; `/info` tells the same. New services stamp the release tag in their image. In an existing Dockerfile, add `ARG VERSION=dev` before the build and `-X github.com/iszla/tegel/core.stampedVersion=$VERSION` to its `-ldflags`; `deploy.sh` passes it already.
- **`modules/ui`** (new): Svelte 5 components that services share, with one `theme.css` for the look of all of them (ADR-0032), and a demo that shows every one.
- **`tegel sync`** and `tegel upgrade` copy those components to `web/src/tegel/ui/` in services with Svelte, write a first `web/src/theme.css`, and remove browser files that tegel no longer has. Files you have edited still stay as they are.
- **`tegel sync`** and `tegel migrations` no longer copy migrations of modules that a service only builds with, by way of another module. They go on with the modules it has migrations of, and name the others. After adding a module yourself, run `tegel migrations <module>`, such as `tegel migrations auth/oidc`; a module whose tables are missing says so at start.
- `modules/auth/oidc`: `allowed_domains` lets in only accounts of your organisation's domains. It checks what each provider vouches for: `email_verified` as in the standard, `hd` at Google or `xms_edov` at Microsoft. Google and Microsoft are recognised by their issuer; `provider` overrides that. The README says how sign-in with both works.
- `modules/auth/oidc`: Microsoft's `common`, `organizations` and `consumers` issuers, which never worked, now stop the app at start and say why.

## v0.11.1 — 2026-12-26

- **`tegel upgrade`** (new command) raises a service's tegel modules to the latest release, runs `go mod tidy`, copies new migrations and browser files as `tegel sync` does, and checks that the code compiles: `go run github.com/iszla/tegel/cmd/tegel@latest upgrade`.
- `modules/sse` and `modules/live`: the browser modules tell the page when contact with the server is lost, with `onLost`, so it doesn't go on showing old figures as if they were current. `onReconnect` tells when it is back.

## v0.11.0 — 2026-12-26

- **`modules/sse`** (new): a server-sent event stream to one reader, for pages that follow something live without `live`'s topics and permissions (ADR-0031). It handles write deadlines, heartbeats, shutdown and rechecking access, and comes with a small JavaScript module that connects again and lets go in hidden tabs. Only the standard library, so it works in any Go service.
- `examples/process` (new): a page that follows a running command, with `modules/sse` alone.
- `modules/auth`: `auth.Recheck` tells, during a request that stays open, whether its user has signed out, been disabled or lost the token since. `modules/session`: `Session.Stored` reads a session again without extending it.
- **`modules/live` takes who may listen as an argument** (breaking): `live.New(app, db, az)` becomes `live.New(app, db, live.Grants(az))`. A service without permissions uses `live.SignedIn(tenants)` instead and doesn't need `authz`. `modules/tenant`: `Resolver.Mode`. `modules/authz`: `ScopesOf`.
- `modules/live`: **ephemeral events**, for progress and other things that are stale a second later. `PublishEphemeral` sends to the pages that listen right now and stores nothing, on topic families with `AllowEphemeral`. `resync` can name the topics to fetch again.
- `modules/live`: `browser/live.js` keeps one stream for a whole page and follows the topics that its parts need.
- **`tegel sync`** (new command) copies the migrations a service doesn't have yet, as `tegel migrations` does, and adds and updates tegel's browser files in `web/src/tegel/`. Files you have edited are left alone. Run it after upgrading tegel modules.
- `cmd/tegel`: `live` no longer brings `authz`. Without it, everyone who is signed in may listen. `sse` is in the module list.
- Business kits: the live connection is now `modules/live`'s browser file, which also notices a connection that has gone silent. The kits need `web/src/tegel/`, which `tegel add kit` and `tegel sync` write.
- `modules/live`: streams end within 30 seconds (`live.recheck`) when their user signs out or is disabled, or the token is revoked, instead of after up to 15 minutes. The connection is now `modules/sse`'s: a service that builds against a local tegel checkout needs a `replace` for it too.
- `modules/live`: a stream over HTTP/2 is no longer cut off when nothing is sent for `write_timeout` (10 s). The browser connected again each time and got what it had missed, so nothing was lost.

## v0.10.1 — 2026-12-21

- `modules/auth/oidc`: a provider that signs with ML-DSA-65, such as grind for an app set to it, works without `signing_algs`. Every algorithm the provider lists that tegel verifies is accepted, ML-DSA-65 included (go-oidc drops it). When a token uses one the provider hadn't listed when asked, it is asked again, at most every 10 seconds. `signing_algs` still narrows what is accepted.
- Kits embedded in `cmd/tegel` match the v0.10.0 module versions again.

## v0.10.0 — 2026-12-21

- **Guests** (ADR-0029): `auth.NewGuest` lets someone without an account into one resource through a link. `Require` refuses guests unless a route adds `auth.Guests()`; `authz` gives them nothing; `live` families with `Guests: true` stream to them. `Principal.Expires` ends any principal at a set time.
- `cmd/tegel`: `ratelimit` is in the module list, so `tegel new --with ratelimit` adds it.
- **Kits are marked as a starting point, not production ready**, in the README, in every kit's README and in the CLI: `tegel new --kit` and `tegel add kit` show a warning and ask before writing anything, or take `--yes`. Without a terminal and without `--yes` they stop. `tegel kits` says so too.
- **`modules/mcp`** (new) **and AI assistants in every business kit:** people connect an assistant such as Claude under Settings → AI assistants, and it works in the tracker, customers and CRM with their rights, or only reads. The tracker's history says when an assistant did something (ADR-0028). A service that gets a kit with `tegel add kit` needs the module first: `go get github.com/iszla/tegel/modules/mcp`, and `mcp.New(app, tokens)` in `main.go` (with `auth.NewTokens` passed to `auth.New`).
- `modules/auth`: `TokenInfo.Attrs` has what a token was issued with.
- `modules/se`: payment references (OCR), bankgiro and plusgiro numbers, the VAT on food by date, reference rates and late interest.
- `workspace` kit: `Post` and `OnPost` hand what should be booked from one kit to another. Form and table styles are shared by all kits.
- `workspace` kit: pages in background tabs close their live connection and catch up when shown again. Before, a browser without HTTP/2 stopped loading pages after about six open tabs. Settings are grouped under the areas' headings.
- `tracker` kit: projects can be renamed. Progress bars show again, the planning table fits beside the backlog, and the menu for adding an epic in My week is no longer cut off.
- `customers` and `crm` kits: their styles no longer change the tracker's pages in services with both (also in v0.9.0). A click anywhere on a row opens it, and the timeline comes last on a customer's page.
- `workspace` kit: the cursor is in the first field when a dialog opens, and delete buttons are red.
- `tracker` kit: the list has a filter for archived tasks and can restore them. Enter in a picker waits for the search instead of taking the first row, and an app's webhook address that isn't allowed is explained in the reader's language.
- `customers` kit: an import without company numbers tells companies by their names (AB, Brf, Ltd and so on).
- `crm` kit: webhooks that don't answer are marked, and webhooks belonging to the tracker's apps are no longer listed or removed there.
- `cmd/tegel`: new services keep the mail folder in a variable, `mailFiles := store.Dir("mail")`, so kits can share it.
- **Swedish in every kit** is rewritten the way people at work say it, in the app, emails, PDFs and messages. English words stay where teams use them, such as Roadmap and Backlog. The style and the word list are in `docs/swedish.md`.
- Kits in the same service no longer change each other's texts: in Swedish the CRM's Pipeline was called Board when the tracker was there too.
- Percentages follow the reader's language, and time is written as `3 h 30 min` in the tracker.

## v0.9.0 — 2026-12-12

- **`modules/automations`** (new): rules people make in a form: when something happens, if conditions match, after a wait, do things. Run from the jobs queue with the rights of whoever made them, with a log, a guard against loops and a limit per hour (ADR-0025).
- **Automations in the `workspace`, `customers` and `crm` kits:** owners make rules under Settings, from ready-made ideas or an empty form, and see in a log what each one did. The CRM can remind about quotes, welcome new customers, move deals and more.
- **Automations in the `tracker` kit:** rules can wait for tasks that are added, change status, are assigned, commented on or due, and can add, move, assign and comment on tasks. In a service with both kits, a won deal can add a task. A task's history names the automation.
- **`workspace` kit:** people choose which notifications they get under Settings, an area can have a heading and a list of its own in the menu, and can bring its own styles.
- **`tracker` kit:** now part of the workspace, next to the CRM when a service has both, and in English and Swedish. `tegel new --kit tracker` adds the `workspace` kit too; `tracker.New` takes it as `Deps.Workspace` instead of the database, users, inbox and live updates. Sign-in, members, notifications, search and theme are the workspace's. The pages moved from `/tracker` to `/app/tracker`, and old links lead there. Staff can start projects of their own. Services that already have the tracker keep their copy as it is.
- **`tracker` kit, boards:** columns are dragged into order (or moved with the arrow keys). Moving a status between columns says so, statuses in no column are a click away, and a column left without one is no longer dropped when the board is saved. What a status counts as is called “Not started”, “Under way”, “Held up” and “Finished”, no longer the same as the statuses a tracker starts with.
- **`tracker` kit, task panel:** the page beside it stays in use: open another task, drag cards or search without closing it first. Its menus no longer push its contents sideways.
- **`tracker` kit, roadmap:** bars no longer run over the task names, and periods and months have a row each.

## v0.8.0 — 2026-12-12

- **`modules/mail`** (new): email over SMTP, queued in the caller's transaction, retried, and logged per tenant. `tegel new --with mail` adds Mailpit to the development setup.
- **`modules/i18n`** (new): texts in several languages for mail, documents and public pages, with dates, numbers and amounts. Missing translations show in English; `i18n missing` lists them.
- **`modules/se`** (new): checks Swedish company and personal numbers, and EU VAT numbers.
- **`workspace` kit** (new): the frame around the business kits at `/app`, with menu, search across kits, members and roles, settings, company switcher, and English and Swedish.
- **`customers` kit** (new): companies and people with contact people, tags and own fields, CSV import and export, and download or erasure of everything about a person.
- **`crm` kit** (new): deals on a drag-and-drop board, follow-ups with reminders, a timeline for each customer with notes, calls, files and sent email, reports, and webhooks. `crm sample` fills it with made-up data. Adds `customers` and `workspace`.
- Kits can require other kits; `tegel new --kit` adds those too, and wires their parts into the workspace.
- `cmd/tegel`: services with `i18n` and `spa` get Lingui for the React app's texts, and `task texts`, which lists missing translations.
- `modules/tenant`: `Resolver.Base` is where a tenant's pages start, for links between tenants.
- Fixed: the kits didn't compile from a fresh clone of this repo. `tegel add kit` now says to regenerate the web client.

## v0.7.0 — 2026-12-12

- **Back-channel logout** in `modules/auth/oidc`, on by default at `/auth/backchannel-logout`: register that URI at the provider, and signing out, disabling or deleting a user there ends their sessions here at once. Providers that send RISC/CAEP events with it also block API tokens of disabled users and update roles; `OnDelete` runs for deleted ones (`users.OnDelete(tokens.RevokeSubject)`).
- `modules/auth/oidc`: `User.Status`, shown by `users list`; `SearchPeople` leaves out deleted users. `modules/auth`: `Tokens.RevokeSubject`.
- **upgrade** `modules/auth/oidc`: migration `V2` (`status`, `status_ms`). Run `tegel migrations` before upgrading, or startup fails the table check.
- `cmd/tegel`: new services with OpenID Connect sign people in again after 24 hours (`session.max_lifetime`), not 30 days.
- Fixed: `task test` in a generated service with Postgres failed on SELinux hosts (Fedora, RHEL). In a service already generated, set `TESTCONTAINERS_RYUK_CONTAINER_PRIVILEGED: "true"` under `env:` in its Taskfile.

## v0.6.1 — 2026-12-12

- Fixed: `tegel new` wrote a `compose.yaml` Docker refuses for services with a keyring and OpenID Connect or Postgres. In a service already generated, move `secrets: [keyring]` below the last line of `environment`.

## v0.6.0 — 2026-12-12

- **OpenID Connect for both kits.** `tegel new --with auth-oidc --kit blog,tracker`: people sign in at your provider instead of with a username and password here, and both web UIs send them there and back. Roles come from the provider's claim (`oidc.roles_claim`).
- `modules/auth`: `Directory` (look up and search the service's users), implemented by `auth/local` and `auth/oidc`. Subject checks see the principal's `Scheme`.
- `modules/auth/oidc`: `WithUserStore(db)` records everyone who signs in (`Get`, `Users`, `People`, `SearchPeople`, `Active`, `users list`); the `preferred_username` claim is in `Attrs["username"]`; in tenant path mode the derived callback URL keeps the tenant's prefix.
- `modules/authz`: `auto_join_tenants` makes everyone who signs in a member the first time they use a listed tenant. Off by default.
- **upgrade** `modules/authz`: migration `V2` (`tegel_authz_joined`). Run `tegel migrations` before upgrading, or startup fails the table check.
- **breaking** kits: `blog.LocalAuthors` is `blog.UserAuthors` and `tracker.LocalPeople` is `tracker.UserPeople`, taking any `auth.Directory`; both `Deps` have `SignInURL`. The blog API's `MeDTO` is `WriterDTO`.
- Fixed: a service with both kits panicked at start (two API types named `MeDTO`).
- `cmd/tegel`: generated Dockerfiles cross-compile (`docker buildx build --platform linux/arm64` needs no emulation).
- `tegeltest`: idle client connections close before the app stops; an unused one could hold up the stop for 5 s.

## v0.5.0 — 2026-12-12

- Security: `golang.org/x/net` v0.64.0 in `modules/telemetry`, `modules/messaging/gcp` and `modules/live`. Build services with Go 1.27.5 or later, which fixes vulnerabilities in `net/http`, `encoding/json` and `mime/multipart`.
- Code review round 2 (2026-12-06): low findings, dogfood issues and four decisions, fixed test-first.
- **upgrade** `modules/auth/totp`: migration `V3` (`pending_ms`); blog kit: migration `V2` (`search_text`); tracker kit: migration `V12` (`tracker_periods.created_ms`). Run `tegel migrations` before upgrading.
- **breaking** core: unknown `TEGEL_*` env vars fail startup (misspelled keys or sections); setting `NAME` and `NAME_FILE` is an error; a map key given twice in an env value is an error.
- **breaking** core: incoming `X-Request-Id` is kept only from `server.trusted_proxies`; middleware order is RequestID → AccessLog → Recover, so a panicking request gets an access record. `middleware.FromTrustedProxy`.
- core: shutdown closes servers after `shutdown_timeout` and hooks get their own time; a second signal exits. An unknown command also shows config errors. `config print` redacts passwords in URLs that don't parse.
- **breaking** `modules/messaging`: a message that keeps failing goes to `poison_topic` (default `tegel_messaging_poison`) after `max_deliveries` (5); permanent errors go there too instead of being dropped. `max_deliveries: 1` restores the old behaviour. `DeliveriesKey` for backends that count deliveries.
- `modules/messaging/nats`: durable consumers survive an app stop (messages published during a deploy were lost); naks back off (`nak_delay` 1s, `nak_max_delay` 1m); deliveries are counted on the server. `modules/messaging/aws`: deliveries counted by SQS's receive count.
- **breaking** `modules/connect`: gRPC reflection is off by default (`reflection: true` in development); health answers are cached for `health_cache` (1s).
- `modules/telemetry`: `trust_incoming` (`all`, `trusted_proxies`, `none`) decides whether inbound trace context and baggage are honoured.
- `modules/webhooks`: auto-disable counts only a failing spell without quiet gaps longer than `retry_for`; the delivery that triggers it, and those pending, are held and sent if the subscription is enabled again. Blocked addresses stay out of the attempt log.
- **breaking** `modules/authz`: a role's `"*"` permission no longer acts as owner; `authz.WithTenants` makes `grant-owner` refuse unknown tenants (wired in scaffolds and kits).
- `modules/auth/totp`: Confirm is throttled and pending secrets expire (`enrolment_timeout`); recovery codes have 80 bits. `modules/auth/local`: disabled users take as long as active ones; setup lock errors are reported; the bootstrap user gets exactly `bootstrap.roles`. `modules/auth`: `Login` fails outside the session middleware. `modules/auth/oidc`: login-attempt sessions expire in 10 min; discovery attempts are shared and failures remembered; a warning for SameSite=Strict cookies.
- `modules/keyring`: generated key IDs are `k<YYYYMMDD>-<6 chars>`.
- `modules/jobs`: reclaimed items past `max_age` die; bulk retry takes the newest dead item per key; runs skipped on a lease error are logged. `modules/cache`: non-string keys are encoded as JSON (existing entries miss once). `modules/live`: `write_timeout` ends streams whose client stops reading. `modules/audit`, `modules/ratelimit`: restart works. NATS and Redis URL credentials are hidden in errors.
- `modules/markdown`: image origins end at a path boundary. `modules/storage`: an FS taken before start reads the opened directory.
- tracker kit: API for tenant members only; a hidden parent's id is never sent; archive/restore are exact and emit `task.updated`, as do labels; works under a tenant path prefix; uploads limit each file, not their sum; late periods get an admin-taken start record; `New` records missing Deps.
- blog kit: `Update` reads inside its transaction; 403 for users without a blog role; exact image URLs only; search folds non-ASCII case on SQLite; one bad image no longer stops variants; host-derived RSS isn't cached publicly.
- `cmd/tegel`: `new --kit` wires the kit's screen into App.tsx and `add kit` prints pasteable wiring; `kits` and `modules` show what each needs; go and npm output only on failure or `--verbose`; files 0644, dirs and scripts 0755; `hello` has a test; README covers ports, keyring and the first user; `new .`; `-mod=readonly` module listing; migrations only with `migrate`; hex `POSTGRES_PASSWORD`; Renovate pins digests; key files out of the docker context; `--help` exits 0.
- Code review fixes (2026-12-06, `_planning/research/2026-12-06-code-review-findings.md`): all high and medium findings fixed test-first, each with a regression test.
- **upgrade** `modules/auth/totp`: new migration `V2__auth_totp_lockout.sql`. Run `tegel migrations` before upgrading, or startup fails the table check.
- `modules/auth/oidc`: `return_to` with a backslash anywhere is refused (open redirect); the JWKS is cached across bearer requests, and a key fetch outage answers 503.
- `modules/auth/local`: lost roles drop from sessions and tokens on the next request; `local.WithSessions` lets `users passwd` end sessions; password hashing is bounded (`hash_concurrency`); the login throttle is per username and client (`ratelimit_login`) with a per-username cap (`ratelimit_login_user`, 100/min); `local.WithClient`.
- `modules/auth/totp`: escalating lockout after failed codes in a row (`lockout_after`, `lockout`, `max_lockout`); `Failures`.
- `modules/auth`: a session principal rejected by `CheckSubjects` is anonymous instead of 401 everywhere.
- `modules/session`: a request that outlives its session no longer expires a freshly issued cookie.
- `modules/authz`: `In(q)` checks read through the caller's transaction (no second pool connection); `RenameGroup` placeholders fixed (cross-tenant rename on SQLite); last-owner guard counts effective owners and locks on Postgres; audit events record the actor.
- **breaking** `modules/webhooks`: `Access` takes the querier; `Emit` checks through its transaction. `modules/inbox`: `Notify` checks through the caller's transaction.
- core: `Command.HooksUntil`; `migrate` starts only the hooks up to itself, so it works on a fresh database. A body put back by middleware survives `SetMaxBody`.
- core/config: `secret:"true"` tag; `config print` hides keyring keys and password/token query parameters in URLs.
- `modules/messaging`, `modules/messaging/sql`, `modules/live`: routers, the outbox forwarder and the live poller run only under `serve`. The outbox retries a rejected message (`max_retries`), then moves it to `poison_topic`.
- `modules/messaging/nats`: consumers use `ack_wait`, existing ones are updated.
- `modules/migrate`: SQLite plans and applies under the write lock; concurrent migrators no longer apply a migration twice.
- `modules/jobs`: `Enqueue` with `Key` retries when the waiting twin is claimed meanwhile. `modules/cache`: `GetOrLoad` keeps the caller's deadline.
- `modules/connect`: connect's per-message limit applies, not the server body limit.
- `modules/openapi`: 5xx causes are logged, not returned. `modules/telemetry`: unknown HTTP methods are `_OTHER`.
- `modules/markdown`: images in links and content after unsafe autolinks are checked; mentions parse in linear time; `DefaultMaxLength` (128 KiB), `WithMaxLength`, `Check`, `ErrTooLong`.
- `modules/files`: `MaxFormBytes` (1 MiB) and `MaxFormFields` (1000); an oversized field is an error, not cut short. `modules/httpclient`: configured headers stay on the first host. `modules/audit`: invalid UTF-8 is stored replaced, not dropped. `modules/ratelimit`: the overflow bucket keeps its period; long keys are hashed.
- tracker kit: no second pool connection inside transactions or while rows are open; keys past int64 are not found; apps get no more than their installer holds; filter trees have a budget; project creation is all or nothing; descriptions over 128 KiB are refused.
- **breaking** blog kit: roles count only in tenants the user is an authz member of (requires `authz`; `LocalAuthors(users, tenants, az)`); the editor works under a tenant path prefix.
- `cmd/tegel`: dev and observability compose ports bind to 127.0.0.1; `add kit a,b` writes nothing unless every kit fits; `new` rejects stray arguments and parses flags after the directory.
- **breaking** core: config struct tags are `config:"…"`; `koanf:"…"` is no longer read. Rename the tags in your own config structs.
- **breaking** module tables come from the service's migrations (ADR-0020). audit, auth (tokens), auth/local, auth/totp, authz, session, jobs, live, inbox and webhooks ship `migrations/` (`<pkg>.Migrations`) and only check their tables at start. `WithTable`/`WithTokenTable` are removed; `session.NewSQLStore` and `jobs.NewSQLStore` take only the database. Existing services: upgrade, run `tegel migrations`, start (V1 adopts existing tables). Databases from before v0.4 start once on v0.4.x first.
- `cmd/tegel`: `tegel migrations` copies module migrations into a service; `new` and `add kit` run it. `sqlite` and `postgres` require `migrate`.
- `modules/migrate`: `Merge`/`MustMerge` renumber several migration sets into one; migrations apply on start for every command, not only `serve`.
- `modules/db`: `CheckTables`.
- core: TLS key pairs load before binding; `Stopping` taken before Start closes at shutdown.
- `modules/session`: **breaking** `Store.Update`; a slow request can no longer undo a logout.
- `modules/messaging`: retries get a fresh context; handling time must fit the broker's redelivery (`Redeliverer`; NATS/SQL/AWS default 3m).
- `cmd/tegel`: scaffolds get a writable `/data` volume and require `POSTGRES_PASSWORD`; `authz` requires `tenant`; the CLI is released in every train.
- `modules/markdown`, `modules/auth/oidc`, blog kit: URLs are checked after decoding; `return_to` can't point at another host.
- `modules/live`: streams only for the tenant's members.
- `modules/ratelimit`: IPv6 clients keyed by /64; a full table forgets idle keys first. `modules/redis`: rate keys expire after one period.
- `modules/auth/local`: cached Basic checks don't count against the login limit.
- `modules/auth`: `Auth.CheckSubjects`; with `users.Active` (auth/local), disabled and deleted users lose their sessions and tokens at once. Wired in scaffolds and kits.
- `modules/auth/oidc`: ID tokens are refused as bearer tokens.
- `modules/authz`: bootstrap only in `bootstrap_tenants` (default `[default]`); `app authz grant-owner <tenant> <user-id>`.
- core: **breaking** the management port listens on `127.0.0.1:9090` and pprof is off (`management.pprof`). Scaffolded Dockerfiles and compose.dev set `TEGEL_MANAGEMENT_ADDR=:9090`; existing services running in containers must set it too.
- `modules/messaging/nats`: streams keep messages for `max_age` (7d), also existing streams; a new consumer group starts at new messages instead of replaying history.
- `modules/webhooks`, `modules/inbox`: documented that access checks and builders see committed data only.
- `modules/audit`: `List` inside a tenant sees only that tenant (`AllTenants` for operators).
- `modules/ssr`: `Protect` reads a multipart form only up to the token.
- `modules/files`: HTML/SVG/XML only as attachments, no sniffing, CSP sandbox.
- `modules/files`: `Accept` needs the name and the content to agree.
- core: config explain redacts secrets inside maps; a failed section isn't also "unknown"; `config.CheckPath`, so bad `management.base_path`, OpenAPI and Prometheus paths are config errors instead of panics.
- `modules/telemetry`: an OTLP endpoint with a trailing slash works.
- `modules/jobs`: a run that loses its lease is cancelled (`ErrLeaseLost`); `Key` dedups against waiting items only.
- `modules/cache`: Delete or Clear during `GetOrLoad` wins.
- `modules/images`: `max_concurrent` (default 2) caps decoding.
- `cmd/tegel`: adding a kit doesn't downgrade the service's modules.

## v0.4.0 — 2026-12-05

- `modules/authz`: tenant membership and scoped role-based access control (roles as permission sets, grants per scope, `Scopes` for list queries, bootstrap role for the first member). `tegel new --with authz`.
- `modules/live`: server-sent event streams by topic, each topic family checked against its own permission; replay from a sequence and a resync signal when a client falls too far behind. `tegel new --with live`.
- `modules/inbox`: in-app notifications, resolved and checked per recipient when read, grouped per item, with per-kind preferences.
- `modules/webhooks`: Standard Webhooks signed deliveries per subscription on the jobs queue, with retries and backoff, an attempt log, redelivery, secret rotation, disabling after long failure (`OnDisabled`), and a receive permission checked at delivery.
- `modules/markdown`: safe GFM rendering with mentions and task references, plus plain text for search.
- `modules/jobs`: a durable queue with retries, leases and tenants, next to the schedules.
- `modules/httpclient`: opt-in SSRF guard checked at every dial (private ranges refused unless allowed).
- `modules/auth`: API tokens are bound to the tenant they were issued in. `modules/audit` records each event's tenant.
- core: a `Stopping` channel for long-lived handlers such as streams.

- ADR-0012: kits, feature areas the CLI copies into a service as source.
- `modules/tenant`: the request's tenant (single by default, or by host or path from config), `tenant.Required`, `From`/`Lookup`/`With`/`Prefix`, `All` for jobs. `tenanttest` checks schemas (`tenant_id` NOT NULL and in every unique index) and isolation (probes as two tenants). `tegel new --with tenant`.
- `modules/images`: JPEG and PNG uploads recognised by content, size and pixel limits checked before decoding, EXIF orientation applied, re-encoded without metadata; width variants (640/1280/1920, never upscaled). `tegel new --with images`.
- `tegel kits`, `tegel new --kit`, `tegel add kit`: kits are copied in as source with imports rewritten and migrations renumbered after the service's, recorded in `.tegel/kits.json`; `add` checks required modules and tegel versions, never overwrites, and prints the wiring. Kits live in `kits/`, are embedded via `task kits:sync`, and are never released.
- `kits/blog`, the first kit: posts written in TipTap and stored as JSON, rendered to HTML on publish from a fixed set of nodes (no browser HTML stored); drafts, scheduled publishing, unpublishing, signed 24-hour preview links; permalinks with 301s from old slugs; server-rendered feed, tag pages, `LIKE` search and RSS 2.0; JPEG/PNG uploads with width variants; writer and editor roles through an `Authors` interface (`LocalAuthors` for tegel's local users); tenant-aware throughout. `tegel new --kit blog`.
- `kits/tracker`: a Jira-like tracker kit: task tree with keys and rollups, boards, custom fields and restricted field groups, saved views, periods and planning, roadmap, worklogs per epic with a My week grid, reports from status intervals (flow, burn-up, cycle/lead time, throughput, aging, planned vs delivered), inbox, live updates, and apps: install from a manifest with a tenant-bound `app:` token, signed webhooks for task and comment events with a delivery log, remote links on tasks. `tegel new --kit tracker`.
- `examples/tracker-app`: a stdlib-only tracker app that verifies signed webhooks and links pull requests through the public API.
- `tegel new --with auth-tokens`: API tokens next to sessions.
- `catalog.Resolve` accepts `group:<name>` (the group's default unless one is picked).

## v0.3.0 — 2026-12-03

First public release, MIT licensed. Every module is at a new version; earlier versions are withdrawn.

- `modules/jobs`: cron schedules without a zone run in UTC, as documented (they used the host's zone).
- `tegel new`: `task verify` builds as a clean clone does (no `go.work`, no local `replace`, tidy `go.mod`), and `task hooks` installs a pre-push hook that runs it. `go.work` is git- and docker-ignored.
- `modules/files`: the built-in content-type table covers documents, images and archives only.
- Release train pinning: `release:apply` writes the train's BOM into `cmd/tegel/catalog/train.json`, and `tegel new` requires those versions of core, tegeltest and the selected modules (unless `--local`).
- `tegel new`: catalog entries for keyring, audit, storage, auth, auth-local, auth-totp, jobs and ssr (with a `views/` package). Keyring services get a `task keys` dev key, a fixed test key and a compose secret.
- `modules/ssr`: server-rendered pages with layouts/partials, per-response nonce CSP, `Protect` (cross-origin + double-submit form token), form decoding with field errors, flash messages, content-hashed static assets and dev reload from disk.
- `modules/audit`: append-only audit log with automatic IP/user agent/request ID, filters (action prefix, actor, target, subject, time), cursor paging and retention.
- `modules/auth/totp`: RFC 6238 second factor with keyring-sealed secrets, otpauth URI + QR, ±1 step window, replay protection, hashed recovery codes, per-user throttling and safe re-enrolment.
- `modules/keyring`: AES-256-GCM encryption at rest under configured master keys, with associated data, key IDs, rotation (`Reseal`), HKDF `Derive`, and a `keyring generate` command.
- `modules/telemetry`: OTel server spans named by route, HTTP + Go runtime metrics, trace IDs in logs, Prometheus `/metrics` on the management port, OTLP export (http/grpc), instrumented outbound transport. `tegel new --with telemetry` adds `compose.observability.yaml` (grafana/otel-lgtm).
- core: `server.trusted_proxies` (client IP from X-Forwarded-For), `middleware.MaxBody` per-route body limits; `BodyLimit` now fails on read instead of answering 413 itself.
- `modules/redis`: shared go-redis client with key prefix and health check; `tegeltest/containers`: Redis, Mailpit, RabbitMQ, S3 via LocalStack.
- Redis backends: `redis.NewCacheStore`, `NewRateStore` (GCRA Lua), `NewSessionStore` (with owner index). `cache` and `ratelimit` gained `Store` interfaces, conformance suites, and context-taking methods.
- `modules/session`: session owners and `DestroyOwner` (log out everywhere / other devices) on memory and SQL stores; `sessiontest` conformance suite. `auth.Login` sets the owner.
- `modules/cache`: generic in-memory TTL + LRU cache with single-flight `GetOrLoad` and stats.
- `modules/storage`: managed local directories with atomic writes, os.Root confinement, age-based expiry and a writability health check.
- `modules/files`: ServeFile/ServeFS/Stream with Range, ETag, Content-Disposition and a built-in content-type table; streaming multipart and raw uploads with size/type limits, SHA-256, safe names, MoveTo. core: `middleware.SetMaxBody`.
- `modules/httpclient`: named outbound clients with timeout, user agent, default headers, idempotency-aware retries with jittered backoff and Retry-After, per-host rate limits.
- `modules/auth/local`: users in SQLite/Postgres, argon2id (bcrypt import + upgrade), HTTP Basic with verification cache, session login routes, race-safe first-run setup and bootstrap admin, per-username throttling, `users` command. core: `WithStdin`/`Stdin`.
- `modules/ratelimit`: per-key token buckets, 429 middleware, `ByIP`.
- `modules/connect`: ConnectRPC/gRPC/gRPC-Web serving with OTel interceptors, panic recovery, error logging, gRPC health from app readiness, server reflection.
- `modules/jobs`: interval and cron schedules, typed on-demand tasks with status, progress and overlap guard, replica-safe via SQL leases (SQLite/Postgres), `jobs run` command, management endpoint.
- `modules/messaging`: Watermill bus (JSON helpers, per-handler consumer groups, retries, permanent errors, poison topic, OTel propagation, correlation IDs, readiness), in-memory broker and a shared conformance suite. Backends: `nats` (JetStream, durable consumers), `sql` (Postgres + transactional outbox for any broker), `gcp` (Pub/Sub), `aws` (SNS→SQS). `tegeltest/containers`: Pub/Sub emulator and LocalStack.
- `modules/auth/oidc`: JWT bearer validation via discovery/JWKS, BFF login flow (code + PKCE, state, nonce) with RP-initiated logout, roles from a claim path; unreachable provider → 503 instead of failed startup.
- `modules/auth`: authenticator chain (session, API tokens, bearer, Basic), `Require` with roles/schemes/challenges, `ErrUnavailable` → 503, revocable hashed API tokens on SQL, `humaauth` for Huma security schemes and guards.
- `modules/session`: server-side sessions (memory / SQL store, hashed keys), `__Host-` cookie, idle + absolute expiry with throttled sliding, CSRF via `http.CrossOriginProtection`. In the `tegel new` catalog.
- `core`: `app.Wrap` installs middleware outside the defaults.
- Architecture decided: ADRs 0001–0010.
- Repo skeleton: go.work, Taskfile, golangci-lint v2 config, GitHub Actions CI on affected modules.
- `tools/repo`: module discovery, affected-module detection, release-train planning/apply with BOM.
- CI disabled on GitHub (workflow_dispatch only); identical local pipeline via `scripts/ci.sh` / `task ci:*`; pinned tool versions.
- README with project overview and developer setup.
- `core`: App with explicit module wiring, lifecycle hooks, collected startup errors, layered config (`config print` with sources), central slog with hierarchical runtime levels, chi server with h2c and default middleware, RFC 9457 problems, health registry, management port (health, info, loggers, pprof), CLI commands.
- `tegeltest`: in-process app harness; `tegeltest/containers`: Postgres (fresh DB per test) and NATS testcontainers helpers.
- `modules/openapi`: Huma v2 on the core router, OpenAPI 3.1 spec, Scalar docs.
- `modules/spa`: embedded SPA serving with index fallback, caching, ETags, API exclusion, Vite dev proxy.
- `modules/db` (+ `db/sqlite`, `db/postgres`): database/sql handle usable as sqlc DBTX, transactions, pool config, connect retry, readiness check.
- `modules/migrate`: Flyway-style versioned/repeatable migrations with checksums, baseline, out-of-order guard, Postgres advisory lock, CLI subcommands.
- `core`: embedded config structs are flattened; URL passwords are redacted in `config print`; `App.CommandName()`, `App.Stdout()`.
- `examples/todo`: SQLite + migrate + sqlc + Huma DTOs + embedded React SPA with a hey-api client (TypeScript 7); e2e tests over real HTTP; spec drift test.
- `openapi`: `openapi [json|yaml]` command prints the spec.
- `core`: commands other than `serve` send stdout logs to stderr so their output is pipeable.
- sqlc v1.31.1 is installed from its release binary by `scripts/install-sqlc.sh` (checksum-pinned, no CGO; `task tools:sqlc`). Generated services get the same script.
- `cmd/tegel`: `tegel new <dir> --module <path> [--with ids] [--local tegel-checkout]` scaffolds a service from an embedded catalog (sqlite, postgres, migrate, openapi, spa), with huh prompts for anything missing; `tegel modules`, `tegel version`. Golden tests plus an integration test that builds, lints and tests every generated variant.
