# workspace (kit)

The frame around the business kits: one signed-in app at `/app` (`/<tenant>/app` in tenant path mode) with a menu, search, languages, a company switcher, members and settings. Other kits add their pages to it. It was copied into this service by `tegel new --kit workspace`, or because another kit needs it, and is this service's own code now. Change anything; there are no updates to merge.

> [!WARNING]
> This kit is a starting point and not production ready. It is tested only by its own tests and has not been reviewed against any business's rules or laws. Read the code and test it for what you use it for before anyone relies on it.

## Where things are

| | |
|---|---|
| `internal/workspace/` | Go: wiring, roles and permissions (`workspace.go`), company and personal settings (`settings.go`), members (`members.go`), search (`search.go`), notifications (`inbox.go`), automations (`automations.go`), the API and `Handle` (`api.go`), texts (`locales/`) |
| `migrations/V<n>__workspace_init.sql` | the tables, numbered after this service's migrations |
| `web/src/workspace/` | the app (Svelte 5): frame (`Shell.svelte`), first page (`Home.svelte`), search (`Search.svelte`), settings, automations (`Automations.svelte`), dates and money (`format.ts`), texts (`locales/*.po`) |
| `web/src/tegel/ui/`, `web/src/theme.css` | tegel's components, which `tegel sync` updates, and the colours and fonts of all of it; rebrand in `theme.css` |
| `web/lingui.config.ts` | how the texts are found in the code |

## How it works

- **A company is a tenant.** Its name and language are set under Settings by an owner. With several tenants, people who belong to more than one get a company switcher.
- **Members and roles.** Everybody has one role in a company: `owner` (may do everything), `staff` or `accountant`. What the last two may do, each kit says. The first user with the auth role `admin` becomes the owner. Owners add people who already have an account. With several companies in the service, only somebody's whole name finds them, so one company can't list another's people.
- **Language.** What a person has chosen, else the company's, else the browser's. The server's texts (`modules/i18n`) follow the same choice. A missing translation shows in English and never fails a build; `task texts` lists them.
- **Search** (Ctrl+K) asks every kit the person has permission for. One that fails is logged and left out.

- **Notifications** are behind the bell: what kits put in `modules/inbox` for the person. Under Settings everybody chooses which kinds they get. Somebody who writes their email address under Settings can get email from the kits too.
- **Automations** (Settings, owners only) are rules people make in a form: when something happens, if it matches, after a while, do things (`modules/automations`). Shown when a kit has registered something that can happen. A rule runs with the rights of whoever saved it last; they are told when it fails or is paused. The log shows what each run did.

## Adding a kit, or your own pages

In Go, the kit's `New` takes the `*workspace.Workspace`:

```go
ws.Allow(workspace.Staff, "customers.view", "customers.edit") // each company gets a permission once
ws.Search(workspace.Source{Kind: "customer", Perm: "customers.view", Find: c.find})
ws.AddTexts(locales)                                          // an embedded locales/ folder

huma.Register(api, op, workspace.Handle(ws, fn))              // 401, 403 and errors as answers
return workspace.Refuse(workspace.ErrConflict, "customers.has_invoices", "Name", c.Name) // in the reader's language
```

**Postings:** a kit whose changes belong in the books says so in the same transaction, and a bookkeeping kit books them. Lines name roles, never accounts; without that kit it does nothing.

```go
ws.PostingRoles(workspace.PostingRole{ID: "bank", Label: "sales.role_bank", Kind: "asset"}, …) // in New
err := ws.Post(ctx, tx, workspace.Posting{ID: "payment:" + id, Settles: "invoice:" + invoice, Date: day, Text: text, Path: "invoices/" + invoice, Lines: …})
```

**Automations:** the kit says what can happen to which records, what can be done, and ideas to start from. Labels are ids of the server's texts.

```go
ws.Automate(workspace.Automation{
	Subjects: []automations.Subject{{ID: "customer", Label: "customers.customer", Fields: fields, Load: c.values}},
	Events:   []automations.EventType{{ID: "customer.created", Label: "customers.event_created", Subject: "customer", Perm: PermView}},
	Actions:  []automations.ActionType{{ID: "customer.tag", Label: "customers.action_tag", Subjects: []string{"customer"}, Params: params, Run: c.autoTag}},
	Records:  map[string]func(context.Context, []string) (map[string]workspace.Hit, error){"customer": c.hits}, // titles and links for the log
	Ideas:    ideas,
})

return ws.Raise(ctx, tx, automations.Event{Type: "customer.created", Record: id, Scope: authz.All, Values: v}) // in the change's transaction
```

`Load` runs with the rights of the rule's owner, so check permissions in it as anywhere else. A refusal from an action ends the run with its text in the log; other errors are tried again. Both calls do nothing when `Deps.Rules` isn't set.

`ws.Person(ctx, id)` gives somebody's name, email address and texts in their language, for mail and notifications.

A permission an owner has taken away from a role isn't given back when the service restarts or gets another kit.

In the frontend, the kit exports an `Area` (`area.ts`), listed in `web/src/main.ts`:

```ts
export const customers: Area = {
  id: "customers",
  messages: (lang) => import(`./locales/${lang}.po`),
  menu: [{ path: "customers", label: msg("Customers"), icon: Building2, perm: "customers.view" }],
  pages: [
    { path: "customers", perm: "customers.view", load: () => import("./List.svelte") },
    { path: "customers/:id", perm: "customers.view", load: () => import("./Customer.svelte") },
  ],
};
```

A page gets the parts of its address that start with `:` as properties, and its code is loaded when somebody goes there. Its heading and its parts go in `<div class="ui-stack">`, built with the components in `web/src/tegel/ui` ([what there is](https://github.com/iszla/tegel/blob/main/modules/ui/README.md)). Links are plain `<a href={link("customers")}>`; what `index.ts` exports is for all kits.

With `label` the area's menu items get a heading, and `Side` is a component shown below them, such as a list of projects. `start` runs once somebody is signed in.

An area can also add to the New button (`create`), the first page (`home`), Settings (`settings`), the headings of search results and icons of notifications (`kinds`), and the icons of its automations' actions (`actions`, by the action's id).

**Adding to another kit's page:** the page has named places, `<Slot name="customer.main" props={{ customer }} />`, and an area fills them with `slots: [{ name: "customer.main", perm: "crm.view", Part: CustomerMain }]`. The page doesn't know who does.

**Texts** are written in English where they are used, and only as plain strings, or they aren't found:

```svelte
{t("Hello, {name}", { name })}
{t("{n, plural, one {# day} other {# days}}", { n })}
{t(msg("Late", "an invoice"))} <!-- a context, when the same English word is two words in another language -->
<Sentence {name} text={(name) => t("{name} wrote", { name })} /> <!-- a name in bold, wherever the language puts it -->
```

**Live changes:** `onLive("crm", (type, id) => reload())`, called while a component starts, runs when the server publishes on that topic (`modules/live`). All of a tab's topics share one connection.

Hiding something in the app is only for show; the server checks every permission itself.

## Tools for AI assistants

With `modules/mcp` in `Deps.MCP`, members connect an AI assistant under Settings, and it works with their rights (ADR-0028). A kit gives it tools from its `New`:

```go
ws.ExplainTools("Tools that start with booking_ are the calendar. …")
workspace.AddTool(ws, mcp.Tool{Name: "booking_find", Title: "Find bookings", Perm: PermView,
	Description: "Finds bookings by day and customer."}, b.toolFind)
```

Take names as well as ids (`Pick`, `PickMember`), write amounts in whole units (`Units`, `FromUnits`), give links with `PageURL`, and leave what can't be undone to people.

## Another language

Add `locales/<language>.yaml` next to each `en.yaml` on the server, and the language to `locales` in `web/lingui.config.ts` and `languages` in `web/src/workspace/language.svelte.ts`. Then run `task texts` and fill in the new `.po` files.
