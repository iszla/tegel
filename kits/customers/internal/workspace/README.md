# workspace (kit)

The frame around the business kits: one signed-in app at `/app` (`/<tenant>/app` in tenant path mode) with a menu, search, languages, a company switcher, members and settings. Other kits add their pages to it. It was copied into this service by `tegel new --kit workspace`, or because another kit needs it, and is this service's own code now. Change anything; there are no updates to merge.

## Where things are

| | |
|---|---|
| `internal/workspace/` | Go: wiring, roles and permissions (`workspace.go`), company and personal settings (`settings.go`), members (`members.go`), search (`search.go`), the API and `Handle` (`api.go`), texts (`locales/`) |
| `migrations/V<n>__workspace_init.sql` | the tables, numbered after this service's migrations |
| `web/src/workspace/` | the app (React): frame (`Shell.tsx`), first page (`Home.tsx`), search (`Search.tsx`), settings, shared parts (`ui.tsx`, `format.ts`), colours and fonts (`tokens.css`; rebrand here), texts (`locales/*.po`) |

## How it works

- **A company is a tenant.** Its name and language are set under Settings by an owner. With several tenants, people who belong to more than one get a company switcher.
- **Members and roles.** Everybody has one role in a company: `owner` (may do everything), `staff` or `accountant`. What the last two may do, each kit says. The first user with the auth role `admin` becomes the owner. Owners add people who already have an account. With several companies in the service, only somebody's whole name finds them, so one company can't list another's people.
- **Language.** What a person has chosen, else the company's, else the browser's. The server's texts (`modules/i18n`) follow the same choice. A missing translation shows in English and never fails a build; `task texts` lists them.
- **Search** (Ctrl+K) asks every kit the person has permission for. One that fails is logged and left out.

## Adding a kit, or your own pages

In Go, the kit's `New` takes the `*workspace.Workspace`:

```go
ws.Allow(workspace.Staff, "customers.view", "customers.edit") // each company gets a permission once
ws.Search(workspace.Source{Kind: "customer", Perm: "customers.view", Find: c.find})
ws.AddTexts(locales)                                          // an embedded locales/ folder

huma.Register(api, op, workspace.Handle(ws, fn))              // 401, 403 and errors as answers
return workspace.Refuse(workspace.ErrConflict, "customers.has_invoices", "Name", c.Name) // in the reader's language
```

A permission an owner has taken away from a role isn't given back when the service restarts or gets another kit.

In React, the kit exports an `Area` (`area.ts`), listed in `web/src/App.tsx`:

```tsx
export const customers: Area = {
  id: "customers",
  messages: (lang) => import(`./locales/${lang}.po`),
  menu: [{ path: "customers", label: msg`Customers`, icon: Building2, perm: "customers.view" }],
  pages: [
    { path: "customers", perm: "customers.view", Page: CustomerList },
    { path: "customers/:id", perm: "customers.view", Page: CustomerPage },
  ],
};
```

An area can also add to the New button (`create`), the first page (`home`), Settings (`settings`) and the headings of search results (`kinds`). Hiding something in the app is only for show; the server checks every permission itself.

## Another language

Add `locales/<language>.yaml` next to each `en.yaml` on the server, and the language to `locales` in `web/lingui.config.ts` and `languages` in `web/src/workspace/language.ts`. Then run `task texts` and fill in the new `.po` files.
