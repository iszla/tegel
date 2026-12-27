<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:14f37c474288b48247f92c0199176eee3a96519b4ac20586d5e572c787d7e6a0 -->
<!--
@component
Amounts over time or in a few groups, as columns; with several `series` they are
stacked, at most six. The same numbers can be shown as a table, which screen readers always get.
-->
<script lang="ts">
  import Button from './Button.svelte'
  import { seriesColor, ticks } from './chart'
  import Legend from './Legend.svelte'
  import Table from './Table.svelte'
  import { language } from './words.svelte'

  let { label, series, data, format = (value) => language.number(value), height = '12rem' }: {
    label: string
    series: string[]
    /** `values` in the order of `series`; `title` is a longer name than fits under the column. */
    data: { name: string; title?: string; values: number[] }[]
    format?: (value: number) => string
    height?: string
  } = $props()

  let width = $state(0)
  let at = $state<number>()
  let asTable = $state(false)

  const sum = (values: number[]) => values.reduce((all, value) => all + value, 0)
  const axis = $derived(ticks(Math.max(0, ...data.map(({ values }) => sum(values))), data.every(({ values }) => values.every(Number.isInteger))))
  const top = $derived(axis.at(-1)!)
  const longest = $derived(axis.map(format).reduce((one, other) => (other.length > one.length ? other : one)))
  // Every name that has room, counted from the last.
  const every = $derived.by(() => {
    const room = width / Math.max(1, data.length)
    const need = Math.max(1, ...data.map(({ name }) => name.length)) * 7 + 10
    return width ? Math.max(1, Math.ceil(need / room)) : 1
  })
  const hovered = $derived(at === undefined ? undefined : data[at])
</script>

<svelte:document onpointerdown={(event) => { if (!(event.target as Element).closest?.('.ui-chart-band')) at = undefined }} />

{#snippet rows()}
    <thead><tr><td></td>{#each series as name (name)}<th scope="col" class="ui-end">{name}</th>{/each}</tr></thead>
    <tbody>{#each data as { name, title, values }, i (i)}<tr><th scope="row">{title ?? name}</th>{#each values as value, j (j)}<td class="ui-end">{format(value)}</td>{/each}</tr>{/each}</tbody>
{/snippet}

<div class="ui-chart" role="group" aria-label={label}>
  <div class="ui-row" style:justify-content="space-between">
    {#if series.length > 1}<Legend names={series} />{:else}<span></span>{/if}
    <Button small variant="ghost" aria-pressed={asTable} onclick={() => { asTable = !asTable; at = undefined }}>{asTable ? language.t.showChart : language.t.showTable}</Button>
  </div>
  {#if asTable}
    <Table {label}>{@render rows()}</Table>
  {:else}
    <div class="ui-chart-plot" aria-hidden="true">
      <div class="ui-chart-axis"><i>{longest}</i>{#each axis as tick (tick)}<span style:bottom="{(tick / top) * 100}%">{format(tick)}</span>{/each}</div>
      <div class="ui-chart-area" style:height bind:clientWidth={width}>
        {#each axis as tick (tick)}<div class="ui-chart-line" style:bottom="{(tick / top) * 100}%"></div>{/each}
        <div class="ui-chart-columns" role="presentation" onpointerleave={(event) => { if (event.pointerType !== 'touch') at = undefined }}>
          {#each data as { values }, i (i)}
            <div class="ui-chart-band" role="presentation" onpointerenter={() => { at = i }} onpointerdown={() => { at = i }}>
              <div class="ui-chart-stack">{#each values as value, j (j)}{#if value > 0}<span style:height="{(value / top) * 100}%" style:--ui-series={seriesColor(j)}></span>{/if}{/each}</div>
            </div>
          {/each}
        </div>
        {#if hovered && at !== undefined}
          {const middle = $derived((at + 0.5) / data.length)}
          <div class="ui-chart-tip" style:bottom="{Math.min((sum(hovered.values) / top) * 100, 100)}%" style:left="{middle * 100}%" style:translate="{-middle * 100}% -6px">
            <b>{hovered.title ?? hovered.name}</b>
            {#each hovered.values as value, j (j)}<div class="ui-chart-tip-row">{#if series.length > 1}<span class="ui-swatch" style:--ui-series={seriesColor(j)}></span>{/if}{series[j]}<b>{format(value)}</b></div>{/each}
          </div>
        {/if}
      </div>
      <div class="ui-chart-names">{#each data as { name }, i (i)}<span>{(data.length - 1 - i) % every === 0 ? name : ''}</span>{/each}</div>
    </div>
    <table class="ui-hidden" aria-label={label}>{@render rows()}</table>
  {/if}
</div>
