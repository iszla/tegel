# 0032 — ui: Svelte components that every service shares

**Status:** accepted · 2026-12-26 · amends ADR-0012 and ADR-0023 (React screens)

Every service with screens has built its own buttons, fields, dialogs, tables and toasts: aklat, gonarr, krymp, grind, timerep, card-collector and the workspace kit. The same hard parts are solved again in each, such as focus in a dialog, Escape with a menu open, a save that fails, or a table on a phone, and a fix in one reaches none of the others.

Where code has been shared, it was copied by hand. grind has the workspace kit's `tokens.css` and `ui.css`, and its `ui.css` already differs. krymp has gonarr's colours.

They are all React, because it is the default choice. krymp and aklat have been ported to Svelte 5 to test the alternative, with the same behaviour. The JavaScript of a first visit went from 85 to 41 kB and from 260 to 55 kB (gzipped). The amount of source stayed about the same.

## Decision

A new module, `modules/ui`, has the components as Svelte 5 source and their look as plain CSS. `tegel sync` copies them into services. Each service has one `theme.css` that decides how all of it looks.

### Three layers

```
web/src/
  theme.css          the service's: written once, never touched again
  tegel/ui/          tegel's: replaced by tegel sync
    tegel.css
    Button.svelte
    Dialog.svelte
    …
```

1. **`theme.css` has only variables.** Changing it changes the whole app.
2. **`tegel.css` is the look of every component**, using only those variables. It works without Svelte, for pages rendered with `ssr`: grind's sign-in, the blog.
3. **The components add behaviour** and use the same classes.

Rules for the CSS:

- **No fixed colours, fonts or radii in `tegel.css` or a component.** A test fails on them.
- **Every class starts with `ui-`**, so none meets a service's own `.card` or `.menu`.
- **Everything is in a cascade layer** (`@layer ui`), so a service's own CSS wins without tricks.
- **No Tailwind,** in the components or in the services that use them. A service styles its own pages with ordinary CSS and the theme's variables, in the `<style>` of each Svelte component, which reaches only that component.

### The theme

It starts from the workspace kit's tokens, which have one value for light and one for dark in `light-dark()`. The page follows the system unless the reader chooses, with `data-theme` on `<html>`.

| Group | Variables |
|---|---|
| Surfaces | `--bg`, `--surface`, `--surface-2`, `--surface-3`, `--line`, `--line-strong` |
| Text | `--ink`, `--ink-2`, `--muted`, `--icon` |
| Accent | `--accent`, `--accent-ink`, `--accent-text`, `--accent-soft` |
| Meaning | `--ok`, `--warn`, `--bad`, `--info`, each with `-soft` and `-ink` |
| Charts | `--chart-1` to `--chart-6` |
| Type | `--font`, `--font-heading`, `--font-mono`, `--text` (the base size) |
| Shape | `--radius-sm`, `--radius`, `--radius-lg`, `--shadow`, `--shadow-pop`, `--focus` |
| Space | `--density` (1 is normal; gonarr's tables want less) |

The names say what a value means and not where it is used: the kit's `--done` and `--blocked` become `--ok` and `--bad`. A service adds variables of its own for what only it has, such as the tracker's task types.

`tegel.css` has a default for each variable. A theme sets only what it changes, and a variable added later doesn't break an older `theme.css`.

### The components

A component belongs here if it knows nothing about the service's domain and at least two services need it.

**First:**

| Group | Components |
|---|---|
| Actions | Button, Menu, CopyField |
| Forms | Field, Input, NumberInput, DateInput, Textarea, Select, Checkbox, Radio, Switch, Choice, SearchInput |
| Overlays | Dialog, FormDialog, Confirm, Popover, Tooltip, Toaster |
| Messages | Notice, Failure, Empty, Skeleton, ProgressBar |
| Content | PageHead, Section, Card, Table, Tabs, Tag, Avatar, Stat, Pager |
| Logic | `Load`, `Action`, `Clock`, page titles, keyboard shortcuts, the theme choice |

**Second:**

| Component | Needed by |
|---|---|
| Combobox | aklat, card-collector, timerep, tracker, customers |
| DataTable (sort, choose columns, rows that open, blocks on phones) | gonarr, aklat; simpler tables in grind and the kits |
| BulkBar | gonarr, aklat, tracker |
| AppShell, UserMenu | aklat, gonarr, grind, timerep, card-collector, workspace |
| SearchPalette | aklat, workspace |
| Charts (columns, bars, legend) | aklat, timerep, tracker, crm |
| PeriodNav | timerep, gonarr |
| SortableList | aklat, tracker, crm |
| FileDrop | aklat, card-collector, tracker, crm, customers |
| SaveBar | grind, timerep, gonarr |

**With the kits (2026-12-27):** Board, Timeline, Panel, Inbox, List, SubNav, Aside, Facts and Details.

**Not here:** whatever is about books, series, cards, hours, tasks or money, and what only one kit has: the tracker's roadmap, week grid, pickers and fields edited in place, the text editor of the blog. Boards and timelines were to stay in their kits too, but crm and the tracker needed the same ones, and nothing in them is about deals or tasks.

Rules for the components:

- **Svelte is the only npm dependency.** The few icons they need are built in; a service passes its own icons as snippets.
- **The browser does what it can:** `<dialog>`, `popover`, `<select>`, `<progress>`, `<input type="date">`.
- **Properties and snippets are the API.** The classes inside a component aren't, and may change.
- **Their own words** ("Close", "Cancel", "Show more") are in English and Swedish, follow the `lang` of the page and can be replaced by the service. All other text comes from the service.

### How it reaches a service

As ADR-0031 does for browser files: the copies belong to tegel, their first line has the version and a hash, `tegel sync` and `tegel upgrade` replace old ones, and an edited one is left alone with a warning.

- **All files are copied, used or not.** Only imported components end up in the JavaScript. `tegel.css` is included whole.
- **To change what a component does,** use its properties and snippets. If that isn't enough, copy it to a folder of your own: from then on it is the service's.

`tegel sync` needs to learn:

- **Other files:** today it copies `*.js` and `*.d.ts` from one folder. It also needs `.svelte`, `.ts` and `.css`, in a folder of their own, each with its kind of comment on the first line.
- **Removing:** a component that tegel no longer has is deleted, if it wasn't edited.
- **Only with Svelte:** a service without `svelte` in `web/package.json` gets a message instead of components.
- **`theme.css`** is written when it is missing, and never after that.
- **Which modules count:** only those whose Go packages the service compiles, and `go mod tidy` drops a module that no Go code imports. So `modules/ui` has a small Go package. It serves `tegel.css` to `ssr` pages, and a service with only a frontend imports it for its side effect of being there: `import _ "github.com/iszla/tegel/modules/ui"`, next to the `embed` of its frontend. The CLI writes that line in new services.

### The router

`router.svelte.ts` and `Pages.svelte` come with the components, on the browser's **Navigation API**. A service lists its pages, each with a path and how to load its code. Links are `<a href>`, and no other component depends on the router.

- **The browser does much of what routers get wrong:** it reports every navigation in one place, scrolls to the top on a new page, and lets a page with unsaved changes refuse to be left.
- **Only addresses of listed pages are taken.** All others load from the server, so `/api`, `/docs` or `/auth` need no exceptions.
- **Going back to a scroll position is ours:** Firefox doesn't do it for a page whose content is fetched after it opens.
- **Older browsers:** Chrome 102, Firefox 147 and Safari 26.2 have the API, all three since January 2026. Before that a link loads the whole page, which still works, since the server answers every path with the app.
- **Tried** in aklat with Chromium and Firefox. Safari remains.
- **Not SvelteKit:** a framework with its own project layout and build.
- **Not sv-router** (0.20.0): one maintainer, before 1.0, doesn't restore the scroll position on Back, and leaves a wrong address after a blocked one. Most web apps in Svelte use SvelteKit, so the routers beside it have few users.

### Testing

- **Behaviour** in Vitest, in `modules/ui`, by role and keyboard. This gives tegel its first Node dependencies outside the kits. They are for development only; `task test` runs them.
- **In a real browser** for what jsdom doesn't have: focus, the top layer, popover positions, phone widths.
- **`modules/ui/demo` shows every component** in every state, and switches between themes like aklat's, gonarr's and the workspace's. If one of them needs more than `theme.css`, the variables are wrong.

## Consequences

- One fix to Dialog reaches every service with its next `tegel upgrade`.
- **All screens are written in Svelte.** The kits' were React until 2026-12-27. A kit with screens doesn't fit in a service whose frontend is made with something else.
- **Lingui works with Svelte, without its macros.** Its core and the `.po` files know nothing of React; only the macros and `<Trans>` did. A text is a call, `t("…")`, and an extractor of about 40 lines finds them. The kits kept their translations.
- An upgrade adds the components' changes to the service's own diff.
- A service gets all components of a version, not a newer Dialog alone.
- **aklat, timerep and card-collector leave Tailwind.** card-collector mostly has CSS of its own already. aklat has the most to rewrite: about 760 class attributes with utilities. timerep has about 320, and loses them when its screens move to Svelte.
- **Until a service is rid of it, page by page,** its Tailwind points its colour names at the theme's variables. Tailwind 3's reset is turned off (`preflight: false`), since it is outside any layer and would win over `@layer ui`; `tegel.css` has a reset of its own. Nobody has to upgrade to Tailwind 4 on the way.

## Order

1. The theme and `tegel.css`, with Button, Field, Input, Dialog and Table, in a demo with several themes. This shows whether one file really decides the look.
2. `tegel sync`.
3. The rest of the first group.
4. krymp uses them, then aklat, which leaves Tailwind page by page: both are in Svelte already.
5. The second group, each when its first service moves to it.
6. The CLI's frontend template: Svelte.
7. Translations, then the kits, workspace first.

gonarr, grind, timerep and card-collector are ported when there is a reason to work on their screens.

## Open

- **Translations in a service without the workspace.** `tegel new` sets up Lingui only with that kit, which has `t`. The components have English and Swedish of their own.
- **gantry** has no Node build and doesn't use tegel. Left out for now.

## Considered

- **Copies that the service owns,** as with shadcn: easy to change, but no fix ever reaches them. grind's `ui.css` shows how fast they part.
- **An npm package:** the usual way, and right if others were to use the components. For services that already follow tegel's versions it adds a registry, a second version to keep in step and another step in every release.
- **React:** no ports, and more ready-made parts. But the reason would only be that it is there, and it costs more JavaScript on every page.
- **Web components,** for any framework: properties, forms, styles and server rendering all get harder, and every service would use the same framework anyway.
- **A finished library** (Bits UI, shadcn-svelte): saves work at first. Most of what it does is now in the browser, and its look and versions would still need wrapping.
- **Tailwind:** quick to write, but the look ends up in class names on every page, where one `theme.css` can change colours and sizes and little else. Every service would need it with the same setup, and pages rendered with `ssr` would need a Node build.
- **Styles inside each Svelte component:** keeps look and behaviour together, but pages without Svelte couldn't use them.
- **As a kit:** kits are for what each service changes, and these must be the same everywhere.
