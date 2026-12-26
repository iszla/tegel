<!--
@component
A table made from `rows`. A press on a heading sorts by it. It can also let the
reader choose columns (`choose`), select rows (`selectable`) and open them
(`more`), and goes through them a page at a time (`size`). On a phone each row is a block.
-->
<script lang="ts" module>
  import type { Snippet } from 'svelte'

  export interface Column<T> {
    key: string
    label: string
    /** What it sorts by, and shows unless there is a `cell`. The row's own `key` by default. */
    value?: (row: T) => string | number | boolean | Date | null | undefined
    cell?: Snippet<[T]>
    /** For numbers: to the right. */
    end?: boolean
    unsortable?: boolean
    /** Can't be hidden. */
    always?: boolean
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
  import Skeleton from './Skeleton.svelte'
  import Table from './Table.svelte'
  import { language } from './words.svelte'

  type Key = string | number

  let { label, rows, columns, key, name, sort = $bindable(), onsort, choose = false, hidden = $bindable([]), selectable = false, selected = $bindable([]), more, size = Infinity, loading = false, empty, tools }: {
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
    selectable?: boolean
    /** Keys of the selected rows. */
    selected?: Key[]
    /** More about a row, below it when it is opened. */
    more?: Snippet<[T]>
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
  const width = $derived(shown.length + (selectable ? 1 : 0) + (more ? 1 : 0))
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
    sort = { by: column.key, desc: sort?.by === column.key && !sort.desc }
    skip = 0
    onsort?.(sort)
  }
  const toggle = <V,>(list: V[], item: V) => (list.includes(item) ? list.filter((other) => other !== item) : [...list, item])
</script>

{#snippet everything(text: boolean)}
  {#snippet words()}{language.t.selectAll}{/snippet}
  <Checkbox label={language.t.selectAll} children={text ? words : undefined} bind:checked={() => all, () => { selected = all ? [] : rows.map(key) }} indeterminate={chosen.size > 0 && !all} />
{/snippet}

<div class="ui-stack">
  <div class={['ui-table-tools', !choose && !tools && 'ui-phone']}>
    <div class="ui-row">
      {#if selectable}<span class="ui-phone">{@render everything(true)}</span>{/if}
      {@render tools?.()}
    </div>
    <div class="ui-row">
      <span class="ui-phone">
        <Menu small button={sortButton}>
          {#each shown.filter((column) => !column.unsortable) as column (column.key)}
            <MenuItem icon={sort?.by === column.key ? (sort.desc ? 'arrow-down' : 'arrow-up') : undefined} onclick={() => sortBy(column)}>{column.label}</MenuItem>
          {/each}
        </Menu>
      </span>
      {#if choose}
        <Menu small button={columnsButton} align="end">
          {#each columns.filter((column) => !column.always) as column (column.key)}
            <MenuItem checked={!hidden.includes(column.key)} onclick={() => { hidden = toggle(hidden, column.key) }}>{column.label}</MenuItem>
          {/each}
        </Menu>
      {/if}
    </div>
  </div>
  <Table {label} blocks>
    <thead>
      <tr>
        {#if selectable}<th class="ui-tight">{@render everything(false)}</th>{/if}
        {#each shown as column (column.key)}
          <th scope="col" class={{ 'ui-end': column.end }} aria-sort={sort?.by === column.key ? (sort.desc ? 'descending' : 'ascending') : undefined}>
            {#if column.unsortable}{column.label}{:else}
              <button type="button" class="ui-table-sort" onclick={() => sortBy(column)}>{column.label}<Icon name={sort?.by === column.key && sort.desc ? 'arrow-down' : 'arrow-up'} /></button>
            {/if}
          </th>
        {/each}
        {#if more}<th class="ui-tight"><span class="ui-hidden">{language.t.details(label)}</span></th>{/if}
      </tr>
    </thead>
    <tbody>
      {#each page as row, i (key(row))}
        {const k = $derived(key(row))}
        <tr aria-selected={selectable ? chosen.has(k) : undefined}>
          {#if selectable}<td class="ui-tight"><Checkbox label={language.t.select(called(row))} bind:checked={() => chosen.has(k), () => { selected = toggle([...chosen], k) }} /></td>{/if}
          {#each shown as column, j (column.key)}
            <td data-label={column.label} class={{ 'ui-end': column.end, 'ui-table-name': j === 0 }}>{#if column.cell}{@render column.cell(row)}{:else}{write(read(column, row))}{/if}</td>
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
  <Pager total={sorted.length} {size} bind:skip={() => start, (next) => { skip = next }} />
</div>

{#snippet sortButton()}<Icon name="sort" />{language.t.sortBy}{/snippet}
{#snippet columnsButton()}<Icon name="columns" />{language.t.columns}{/snippet}
