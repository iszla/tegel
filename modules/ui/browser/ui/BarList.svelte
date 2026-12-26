<!-- @component The largest of something, longest bar first as the caller sorts them. Every value is written out. -->
<script lang="ts">
  import { language } from './words.svelte'

  let { label, items, format = (value) => language.number(value), max, color = 1 }: {
    label: string
    /** `note` is more about one of them, such as what else was counted. */
    items: { name: string; value: number; href?: string; note?: string }[]
    format?: (value: number) => string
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
      <span class="ui-bars-value">{format(item.value)}</span>
      <span class="ui-bars-track" aria-hidden="true">{#if item.value > 0}<span style:width="{most ? Math.min(100, (item.value / most) * 100) : 0}%"></span>{/if}</span>
      {#if item.note}<span class="ui-bars-note">{item.note}</span>{/if}
    </li>
  {/each}
</ul>
