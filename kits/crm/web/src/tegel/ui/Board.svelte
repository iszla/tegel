<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:ff35b6efda8ddb5dc147964c5b69a7ccd2cbed99a6b32b7baa73ba1510ba59ef -->
<!--
@component
Cards in columns, to drag from one to another with the mouse. `groups` divides
it in rows too, which can be folded. `zones` are places below to drop a card
that leaves the board, such as "Won". On a phone a column fills the screen.
A finger or a keyboard can't drag: what a card opens must have another way.
-->
<script lang="ts" module>
  import type { Component } from 'svelte'
  import type { IconName } from './Icon.svelte'

  export interface BoardColumn {
    id: string
    name: string
    icon?: IconName | Component<any>
    /** After the name, such as a sum. */
    note?: string
    /** Takes no cards. */
    fixed?: boolean
  }
  export interface BoardZone {
    id: string
    name: string
    icon?: IconName | Component<any>
    note?: string
    tone?: 'plain' | 'ok' | 'bad'
  }
</script>

<script lang="ts" generics="T">
  import type { Snippet } from 'svelte'
  import Icon from './Icon.svelte'
  import { language } from './words.svelte'

  let { label, columns, items, key, column, href, onmove, groups, group, folded = [], onfold, band, zones, lit, children }: {
    label: string
    columns: BoardColumn[]
    items: T[]
    key: (item: T) => string
    /** The column a card is in. */
    column: (item: T) => string
    /** What a card opens. */
    href: (item: T) => string
    /** A card was dropped in another column, group or zone. Without it nothing can be dragged. */
    onmove?: (item: T, column: string, group: string) => void
    groups?: { id: string; name: string }[]
    /** The group a card is in. */
    group?: (item: T) => string
    /** The groups that are folded. */
    folded?: string[]
    onfold?: (folded: string[]) => void
    /** What stands before a group's name, such as an `Avatar`. */
    band?: Snippet<[string]>
    zones?: BoardZone[]
    /** Changed just now, by somebody else. */
    lit?: (item: T) => boolean
    /** Draws a card. */
    children: Snippet<[T]>
  } = $props()

  const id = $props.id()
  let dragged = $state.raw<T>()
  let over = $state('')

  const rows = $derived((groups ?? [{ id: '', name: '' }]).map((row) => ({ ...row, folded: folded.includes(row.id), items: groups && group ? items.filter((item) => group(item) === row.id) : items })))
  // The headings, then for each group its name and, unless it is folded, its cards. The last fills what is left.
  const lines = $derived(['auto', ...rows.flatMap((row) => [...(groups ? ['auto'] : []), ...(row.folded ? [] : ['auto'])]).slice(0, -1), '1fr'].join(' '))

  /** Makes an element take the card that is dragged. */
  const target = (place: string, to: string, row: string, open = true) => ({
    ondragover: (event: DragEvent) => {
      if (dragged === undefined || !open) return
      event.preventDefault()
      if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
      over = place
    },
    ondragleave: (event: DragEvent & { currentTarget: HTMLElement }) => {
      if (over === place && !event.currentTarget.contains(event.relatedTarget as Node | null)) over = ''
    },
    ondrop: (event: DragEvent) => {
      if (dragged === undefined || !open) return
      event.preventDefault()
      const item = dragged
      dragged = undefined
      over = ''
      if (column(item) !== to || (groups && group && group(item) !== row)) onmove?.(item, to, row)
    },
  })
  const fold = (row: string) => onfold?.(folded.includes(row) ? folded.filter((other) => other !== row) : [...folded, row])
</script>

{#snippet mark(icon: IconName | Component<any> | undefined)}
  {const Own = $derived(typeof icon === 'string' ? undefined : icon)}
  {#if typeof icon === 'string'}<Icon name={icon} />{:else if Own}<Own class="ui-icon" aria-hidden="true" />{/if}
{/snippet}

<!-- It scrolls sideways when the columns don't fit; the cards in it can be reached by the keyboard. -->
<div class="ui-board" role="region" aria-label={label}>
  <div class="ui-board-grid" style:--ui-columns={columns.length} style:grid-template-rows={lines}>
    {#each columns as col, i (col.id)}
      <div class="ui-board-head" id="{id}-{i}">
        {@render mark(col.icon)}
        <span class="ui-board-name" title={col.name}>{col.name}</span>
        <span class="ui-count">{language.number(items.filter((item) => column(item) === col.id).length)}</span>
        {#if col.note}<span class="ui-board-note">{col.note}</span>{/if}
      </div>
    {/each}
    {#each rows as row, r (row.id)}
      {#if groups}
        <div class="ui-board-band">
          <button type="button" aria-expanded={!row.folded} onclick={() => fold(row.id)}>
            <Icon name="right" />{@render band?.(row.id)}<span id="{id}-row-{r}">{row.name}</span>
            <span class="ui-count">{language.number(row.items.length)}</span>
          </button>
        </div>
      {/if}
      {#if !row.folded}
        {#each columns as col, i (col.id)}
          {const place = $derived(`${r} ${i}`)}
          <ul class={['ui-board-cell', over === place && 'ui-board-over', col.fixed && 'ui-board-fixed']} aria-labelledby={groups ? `${id}-${i} ${id}-row-${r}` : `${id}-${i}`} {...target(place, col.id, row.id, !col.fixed)}>
            {#each row.items.filter((item) => column(item) === col.id) as item (key(item))}
              <li>
                <a class={['ui-board-card', dragged === item && 'ui-board-dragged', lit?.(item) && 'ui-board-lit']} href={href(item)} draggable={onmove ? 'true' : 'false'}
                  ondragstart={(event) => {
                    event.dataTransfer?.setData('text/plain', event.currentTarget.innerText)
                    if (event.dataTransfer) event.dataTransfer.effectAllowed = 'move'
                    dragged = item
                  }}
                  ondragend={() => { dragged = undefined; over = '' }}>{@render children(item)}</a>
              </li>
            {/each}
          </ul>
        {/each}
      {/if}
    {/each}
  </div>
</div>
{#if zones && onmove}
  <!-- Only for the mouse, so there is nothing here to read out. -->
  <div class={['ui-board-zones', dragged !== undefined && 'ui-board-ready']} aria-hidden="true">
    {#each zones as zone (zone.id)}
      <div class={['ui-board-zone', `ui-tone-${zone.tone ?? 'plain'}`, over === zone.id && 'ui-board-over']} {...target(zone.id, zone.id, '')}>
        {@render mark(zone.icon)}{zone.name}{#if zone.note}<span class="ui-board-note">{zone.note}</span>{/if}
      </div>
    {/each}
  </div>
{/if}
