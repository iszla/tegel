<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:ecab3f4d60e0ed0afd4feee61ccae962040ec37444eba4ba301d8ab049213f3e -->
<!-- @component The largest of something, longest bar first as the caller sorts them. Every value is written out. -->
<script lang="ts" generics="T extends { name: string; value: number; href?: string; note?: string }">
  import { language } from './words.svelte'

  let { label, items, format = (value) => language.number(value), max, color = 1 }: {
    label: string
    /** `note` is more about one of them, on a line of its own. */
    items: T[]
    /** Gets the item too, for what else there is to say about it. */
    format?: (value: number, item: T) => string
    /** What a full bar is; the largest value by default. */
    max?: number
    color?: 1 | 2 | 3 | 4 | 5 | 6
  } = $props()

  const most = $derived(max ?? Math.max(0, ...items.map(({ value }) => value)))
</script>

<ul class="ui-bars" aria-label={label} style:--ui-series="var(--chart-{color})">
  {#each items as item (item.name)}
    <li class="ui-bars-row">
      <span class="ui-bars-name">{#if item.href}<a class="ui-link" href={item.href}>{item.name}</a>{:else}{item.name}{/if}</span>
      <span class="ui-bars-value">{format(item.value, item)}</span>
      <span class="ui-bars-track" aria-hidden="true">{#if item.value > 0}<span style:width="{most ? Math.min(100, (item.value / most) * 100) : 0}%"></span>{/if}</span>
      {#if item.note}<span class="ui-bars-note">{item.note}</span>{/if}
    </li>
  {/each}
</ul>
