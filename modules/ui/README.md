# ui

Svelte 5 components that tegel's services share, with their look in plain CSS (ADR-0032). One `theme.css` in each service decides how all of it looks.

## The demo

```sh
cd modules/ui
npm ci
npm run dev      # http://localhost:5180
```

It shows every component with its code, in light and dark, English and Swedish, and with themes like those of aklat, gonarr, grind, timerep and card-collector. "Edit theme.css" changes the look while you type.

## In a service

With `svelte` in `web/package.json`, import the module in the Go code, next to the embedded frontend. That line is what makes it a module of the service:

```go
import _ "github.com/iszla/tegel/modules/ui"
```

Then `go get github.com/iszla/tegel/modules/ui` and `tegel sync`. It copies the components to `web/src/tegel/ui/` and writes a first `web/src/theme.css`, which is yours from then on. The components belong to tegel: later syncs replace them and remove those that tegel no longer has, but leave files you have edited alone. To change what a component does, use its properties and snippets, or copy it to a folder of your own.

Load the look before the service's own CSS:

```ts
import './tegel/ui/tegel.css'
import './theme.css'
```

`tegel.css` has a default for every variable, listed at its top. `theme.css` sets those that should be different:

```css
:root {
  --accent: light-dark(#6B2FB3, #C9A2FF);
  --accent-ink: light-dark(#FFFFFF, #1B0B2E);
  --radius: 10px;
  --density: 0.9;
}
```

`--accent-text`, and the `-soft` colours of the accent, `--ok`, `--warn`, `--bad` and `--info`, are made from their colours unless a theme sets them. An accent needs its `--accent-ink`: the text on it.

Everything is in `@layer ui`, so a service's own CSS wins, also rules for plain elements: `button { … }` or Tailwind's preflight changes the components too. Put such rules in a layer before `ui`, or remove them. Build both files together: Vite may rewrite `light-dark()` for older browsers, which only works when it sees them all.

Beside the pages, once:

```svelte
<Toaster />
<Confirm />
```

A few classes are for the service's own markup: `ui-stack` for the parts of a page, `ui-row` for things on a line, `ui-fields` for short fields beside each other, `ui-stats` around several `Stat`, and `ui-prose` around text that was written with headings and lists, such as rendered Markdown.

A page in `AppShell` gets at most `--ui-page` wide, 96rem unless `theme.css` says otherwise. With the menu at the side it starts at the left, with the menu across the top it is in the middle. Mark what needs all of the window with `data-full-width`: a whole page, such as a board, or one part of a `ui-stack`, such as a wide table. The other parts then stay as wide as on other pages.

```svelte
<div class="ui-stack" data-full-width>…</div>
```

## What there is

| Group | Components |
|---|---|
| Actions | `Button`, `Menu` with `MenuItem`, `CopyField` |
| Forms | `Field`, `Input`, `NumberInput`, `DateInput`, `Textarea`, `Select`, `Combobox`, `Checkbox`, `CheckboxGroup`, `Radio`, `Switch`, `Choice`, `ThemeChoice`, `SearchInput`, `FileDrop`, `SaveBar` |
| Overlays | `Dialog`, `FormDialog`, `Panel`, `FolderPicker`, `Confirm`, `Popover`, `Tooltip`, `Toaster` |
| Messages | `Notice`, `Failure`, `Empty`, `Skeleton`, `ProgressBar` |
| Content | `PageHead`, `Section`, `Card`, `Tabs`, `Aside`, `Details`, `Facts` with `Fact`, `Timeline` with `TimelineItem`, `Tag`, `Avatar`, `Stat`, `PeriodNav`, `Icon` |
| Tables and lists | `List` with `ListItem`, `Table`, `DataTable` (`wide` for many columns), `Sideways`, `BulkBar`, `Pager`, `SortableList`, `Board` |
| Charts | `ColumnChart`, `BarList`, `SplitBar`, `Legend` |
| Frame | `AppShell`, `SubNav`, `Pages`, `UserMenu`, `Inbox`, `SearchPalette` with `SearchButton`, `SignIn` |

| File | What it has |
|---|---|
| `load.svelte.ts` | `Load` fetches for a page, `Action` runs what a click asks for, `Clock` is for "2 min ago" |
| `toast.svelte.ts`, `confirm.svelte.ts` | `toast.ok('Saved')`, `await confirm({ title: 'Delete it?', danger: true })`, and `await choose({ title: 'Delete the files too?', answers: [{ value: 'keep', label: 'Keep them' }, …] })` for more than yes and no |
| `router.svelte.ts` | `Router`: the pages and the address |
| `fake-navigation.ts` | For tests: the browser's Navigation API, which jsdom doesn't have |
| `signin.ts` | `signIn` for `SignIn`, with the accounts of `auth/local` |
| `page.svelte.ts` | `pageTitle`, `theme` |
| `shortcuts.ts` | Keys for the whole page |
| `words.svelte.ts` | The components' own words, in the language of `<html lang>`: English or Swedish. `language.replace({ … })` changes them |
| `period.ts`, `number.ts` | Weeks and months, and numbers as people write them |
| `field.ts` | `useField()` ties a control of a service's own to the `Field` around it |

Each component says what it is for in a comment at its top, which editors show.

## Pages and addresses

A service lists its pages in a file of its own:

```ts
// routes.ts
export const router = new Router([
  { path: '/', load: () => import('./pages/Home.svelte') },
  { path: '/books/:id', load: () => import('./pages/Book.svelte') },
])
```

`<Pages {router} />` shows the page at the address. `Book.svelte` gets `id` as a property, and its code is loaded when it is first shown. Every page also gets what else you give `Pages`: `<Pages {router} user={me} />`.

- **Links are plain:** `<a href="/books/5">`. The browser's Navigation API reports them all to the router. It takes those that lead to a page in the list; any other, such as `/docs` or `/api`, loads from the server as usual.
- **Tabs:** in `/books/:id/:tab?` the tab may be left out, and changing it stays in the page. Another `id` is another page, which starts anew.
- **Moving from code:** `router.navigate('/books/5')`, with `{ replace: true }` to leave no step in the history.
- **The address:** `router.path`, `router.search` (the query's parameters) and `router.setSearch(params, { replace: true })`, for filters that should survive a reload.
- **Unsaved changes:** `$effect(() => router.guard(() => !changed || window.confirm('Drop the changes?')))` asks before another page is shown. The browser's own `beforeunload` is for leaving the app.
- **Back** returns to where the page was scrolled to, also when its content is fetched again.
- **More about a page:** a route can have fields of the service's own, such as `admin: true`, and `router.page?.route` has them.
- **`router.prefetch(path)`** loads a page's code ahead of time, for example when its link is hovered.

Browsers from before 2026 may not have the Navigation API. There every link loads the page from the server, which works too: `modules/spa` answers each path with the app.

In tests, import `fake-navigation.ts` in the setup file, before the router. `navigation.left` there has the addresses that were left to the browser.

## Without Svelte

The classes work on plain HTML, for pages rendered with `ssr`. `ui.CSS` is `tegel.css`.

## Tests

- `npm test`: behaviour, and the rules for the CSS: no fixed colours outside the variables, only `ui-` classes, everything in the layer, and an example for every component. `go test` runs it with `npm run check` when `node_modules` is there.
- `npm run build && npm run test:browser`: every demo page in Chromium with axe, in every theme, light and dark, also as on a phone, and what jsdom can't do: focus, layers, positions.
