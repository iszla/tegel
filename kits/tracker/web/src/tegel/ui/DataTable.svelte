<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:12df0d227e3236879472f840283c557fa40e241d9e1f04c968b5214b84df1862 -->
<!--
@component
A table made from `rows`. A press on a heading sorts by it. It can also let the
reader choose columns (`choose`), select rows (`selectable`) and open them
(`more`) or go to their pages (`href`), and goes through them a page at a time (`size`). On a phone each row is a block.
With `wide`, for many columns: the headings and the first column stay in view, and it scrolls sideways from
anywhere, also on a phone. Only the first cell of a row is then its link.
-->
<script lang="ts" module>
  import type { Snippet } from 'svelte'

  export interface Column<T> {
    key: string
    label: string
    /** What it sorts by, and shows unless there is a `cell`. The row's own `key` by default. */
    value?: (row: T) => string | number | boolean | Date | null | undefined
    /** What it shows, when that isn't the `value` it sorts by. */
    text?: (row: T) => string
    /** What it shows, as markup. It gets the column too, so that several can share one. */
    cell?: Snippet<[T, Column<T>]>
    /** For numbers: to the right. */
    end?: boolean
    unsortable?: boolean
    /** For buttons: its label is only for screen readers, and it can't be sorted by. */
    bare?: boolean
    /** The first press on its heading sorts the largest first. */
    desc?: boolean
    /** Can't be hidden. */
    always?: boolean
    /** Its width (rem) in a table that is `wide`: 10 by default. */
    width?: number
  }
  export interface Sort { by: string; desc: boolean }
</script>

<script lang="ts" generics="T">
  import Checkbox from './Checkbox.svelte'
  import Icon from './Icon.svelte'
  import Menu from './Menu.svelte'
  import MenuItem from './MenuItem.svelte'
  import Button from './Button.svelte'
  import Empty from './Empty.svelte'
  import Pager from './Pager.svelte'
  import Sideways from './Sideways.svelte'
  import Skeleton from './Skeleton.svelte'
  import Table from './Table.svelte'
  import { language } from './words.svelte'

  type Key = string | number

  let { label, rows, columns, key, name, sort = $bindable(), onsort, choose = false, hidden = $bindable([]), hiddenFirst, selectable = false, selected = $bindable([]), partial = false, more, href, wide = false, size = Infinity, loading = false, empty, tools }: {
    label: string
    rows: T[]
    columns: Column<T>[]
    key: (row: T) => Key
    /** What a row is called, for the names of its buttons. Its first column by default. */
    name?: (row: T) => string
    sort?: Sort
    /** The rows come sorted, from the server: it is told what to sort by. */
    onsort?: (sort: Sort) => void
    choose?: boolean
    /** Keys of the columns that aren't shown. */
    hidden?: string[]
    /** What `hidden` is until the reader changes it: the button for columns can go back to it. */
    hiddenFirst?: string[]
    selectable?: boolean
    /** Keys of the selected rows. */
    selected?: Key[]
    /** There are more rows elsewhere, so they can't all be selected. */
    partial?: boolean
    /** More about a row, below it when it is opened. */
    more?: Snippet<[T]>
    /** The page of a row: all of the row is a link to it. */
    href?: (row: T) => string | undefined
    /** For many columns: headings and first column stay, and it scrolls sideways. */
    wide?: boolean
    size?: number
    loading?: boolean
    /** Instead of "Nothing here yet". */
    empty?: Snippet
    /** Beside the button for columns, such as filters. */
    tools?: Snippet
  } = $props()

  const id = $props.id()
  let opened = $state<Key[]>([])
  let skip = $state(0)

  const shown = $derived(columns.filter((column) => column.always || !hidden.includes(column.key)))
  const sortable = $derived(shown.filter((column) => !column.unsortable && !column.bare))
  const width = $derived(shown.length + (selectable ? 1 : 0) + (more ? 1 : 0))
  const SELECT = 2.75
  const OPEN = 3.75
  const least = $derived(shown.reduce((sum, column) => sum + (column.width ?? 10), (selectable ? SELECT : 0) + (more ? OPEN : 0)))
  const rem = (size: number) => (wide ? `${size}rem` : undefined)
  let scrolled = $state(false)
  let copied = $state<HTMLElement>()
  const read = (column: Column<T>, row: T) => (column.value ? column.value(row) : (row as Record<string, unknown>)[column.key]) as string | number | boolean | Date | null | undefined
  const write = (value: ReturnType<typeof read>) => (value == null ? '' : typeof value === 'number' ? language.number(value) : value instanceof Date ? value.toLocaleDateString(language.locale) : String(value))
  const called = (row: T) => name?.(row) ?? write(read(columns[0], row))

  const sorted = $derived.by(() => {
    const column = sort && !onsort && columns.find((c) => c.key === sort!.by)
    if (!column) return rows
    const compare = new Intl.Collator(language.locale, { numeric: true, sensitivity: 'base' }).compare
    const way = sort!.desc ? -1 : 1
    return [...rows].sort((one, other) => {
      const a = read(column, one)
      const b = read(column, other)
      // Those without a value are last, whichever way.
      if (a == null || b == null) return a == null ? (b == null ? 0 : 1) : -1
      return way * (typeof a === 'string' && typeof b === 'string' ? compare(a, b) : Number(a) - Number(b))
    })
  })
  const start = $derived(skip < sorted.length ? skip : 0)
  const page = $derived(size === Infinity ? sorted : sorted.slice(start, start + size))

  const keys = $derived(new Set(rows.map(key)))
  const chosen = $derived(new Set(selected.filter((k) => keys.has(k))))
  const all = $derived(rows.length > 0 && chosen.size === rows.length)

  function sortBy(column: Column<T>) {
    sort = { by: column.key, desc: sort?.by === column.key ? !sort.desc : !!column.desc }
    skip = 0
    onsort?.(sort)
  }
  function follow(event: UIEvent) {
    const element = event.target as HTMLElement
    if (element.id !== `${id}-table`) return
    scrolled = element.scrollLeft > 0
    if (copied) copied.scrollLeft = element.scrollLeft
  }
  const toggle = <V,>(list: V[], item: V) => (list.includes(item) ? list.filter((other) => other !== item) : [...list, item])
</script>

{#snippet everything(text: boolean, copy = false)}
  {#snippet words()}{language.t.selectAll}{/snippet}
  <Checkbox aria-label={text ? undefined : language.t.selectAll} children={text ? words : undefined} bind:checked={() => all, () => { selected = all ? [] : rows.map(key) }} indeterminate={chosen.size > 0 && !all} disabled={partial} tabindex={copy ? -1 : undefined} />
{/snippet}

{#snippet show(column: Column<T>, row: T)}{#if column.cell}{@render column.cell(row, column)}{:else}{column.text?.(row) ?? write(read(column, row))}{/if}{/snippet}

{#snippet head(copy = false)}
  <thead>
    <tr>
      {#if selectable}<th class="ui-tight ui-table-stay" style:width={rem(SELECT)} title={partial ? language.t.loadToSelect : undefined}>{@render everything(false, copy)}</th>{/if}
      {#each shown as column, j (column.key)}
        <th scope="col" class={{ 'ui-end': column.end, 'ui-table-stay': j === 0 }} style:width={rem(column.width ?? 10)} aria-sort={sort?.by === column.key ? (sort.desc ? 'descending' : 'ascending') : undefined}>
          {#if column.bare}<span class="ui-hidden">{column.label}</span>{:else if column.unsortable}{column.label}{:else}
            <button type="button" class="ui-table-sort" tabindex={copy ? -1 : undefined} onclick={() => sortBy(column)}>{column.label}<Icon name={sort?.by === column.key && sort.desc ? 'arrow-down' : 'arrow-up'} /></button>
          {/if}
        </th>
      {/each}
      {#if more}<th class="ui-tight" style:width={rem(OPEN)}><span class="ui-hidden">{language.t.details(label)}</span></th>{/if}
    </tr>
  </thead>
{/snippet}

<div class="ui-stack">
  {#if !wide || choose || tools}
    <div class={['ui-table-tools', !choose && !tools && 'ui-phone']}>
      <div class="ui-row">
        {#if selectable && !wide}<span class="ui-phone">{@render everything(true)}</span>{/if}
        {@render tools?.()}
      </div>
      <div class="ui-row">
        {#if !wide && sortable.length}
          <span class="ui-phone">
            <Menu small button={sortButton}>
              {#each sortable as column (column.key)}
                <MenuItem icon={sort?.by === column.key ? (sort.desc ? 'arrow-down' : 'arrow-up') : undefined} onclick={() => sortBy(column)}>{column.label}</MenuItem>
              {/each}
            </Menu>
          </span>
        {/if}
        {#if choose}
          <Menu small button={columnsButton} align="end">
            {#each columns.filter((column) => !column.always) as column (column.key)}
              <MenuItem checked={!hidden.includes(column.key)} onclick={() => { hidden = toggle(hidden, column.key) }}>{column.label}</MenuItem>
            {/each}
            {#if hiddenFirst}<hr /><MenuItem onclick={() => { hidden = hiddenFirst }}>{language.t.reset}</MenuItem>{/if}
          </Menu>
        {/if}
      </div>
    </div>
  {/if}
  {#if wide}
    <div>
      <div class={['ui-table-wide', scrolled && 'ui-scrolled', selectable && 'ui-selectable']} style:--ui-select={rem(SELECT)} onscrollcapture={follow}>
        <!-- Headings can't stay in the window from inside something that scrolls sideways, so a copy of them does. -->
        <div aria-hidden="true" onmousedown={(event) => event.preventDefault()}>
          <div bind:this={copied} class="ui-table"><table style:min-width={rem(least)} style:table-layout="fixed">{@render head(true)}</table></div>
        </div>
        {@render table()}
      </div>
      <Sideways controls="{id}-table" />
    </div>
  {:else}{@render table()}{/if}
  <Pager total={sorted.length} {size} bind:skip={() => start, (next) => { skip = next }} />
</div>

{#snippet sortButton()}<Icon name="sort" />{language.t.sortBy}{/snippet}
{#snippet columnsButton()}<Icon name="columns" />{language.t.columns}{/snippet}

{#snippet table()}
  <Table {label} id="{id}-table" blocks={!wide} width={rem(least)}>
    {@render head()}
    <tbody>
      {#each page as row, i (key(row))}
        {const k = $derived(key(row))}
        {const address = $derived(href?.(row))}
        <tr aria-selected={selectable ? chosen.has(k) : undefined}>
          {#if selectable}<td class="ui-tight ui-table-stay"><Checkbox aria-label={language.t.select(called(row))} bind:checked={() => chosen.has(k), () => { selected = toggle([...chosen], k) }} /></td>{/if}
          {#each shown as column, j (column.key)}
            <td data-label={column.bare ? undefined : column.label} class={{ 'ui-end': column.end, 'ui-table-name': j === 0, 'ui-table-stay': j === 0 }}>{#if j === 0 && address !== undefined}<a class="ui-table-link" href={address}>{@render show(column, row)}</a>{:else}{@render show(column, row)}{/if}</td>
          {/each}
          {#if more}
            <td class="ui-tight"><Button small square variant="ghost" aria-label={language.t.details(called(row))} aria-expanded={opened.includes(k)} aria-controls={opened.includes(k) ? `${id}-${i}` : undefined} onclick={() => { opened = toggle(opened, k) }}><Icon name={opened.includes(k) ? 'up' : 'down'} /></Button></td>
          {/if}
        </tr>
        {#if more && opened.includes(k)}<tr class="ui-table-more" id="{id}-{i}"><td colspan={width}>{@render more(row)}</td></tr>{/if}
      {:else}
        <tr><td colspan={width}>{#if loading}<Skeleton />{:else if empty}{@render empty()}{:else}<Empty title={language.t.nothing} />{/if}</td></tr>
      {/each}
    </tbody>
  </Table>
{/snippet}
