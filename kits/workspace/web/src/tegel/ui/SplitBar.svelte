<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:3168574eb2d1c7b38b1fde110da54f08d3bcf4ecbc28e5b637a19474848e226c -->
<!--
@component
One bar divided by how large each part is, in the order given. `label` says
what it is to those who can't see it, with every part; without one it is
hidden from them, for when the same numbers stand beside it. `Legend` shows
which colour is which.
-->
<script lang="ts">
  import { seriesColor } from './chart'
  import { language } from './words.svelte'

  let { label, parts, total = 0, format = (value) => language.number(value) }: {
    label?: string
    /** `color` is any CSS colour, instead of the theme's next chart colour. */
    parts: { name: string; value: number; color?: string }[]
    /** What the whole width stands for, when that is more than the parts together. */
    total?: number
    format?: (value: number) => string
  } = $props()

  const rest = $derived(total - parts.reduce((sum, part) => sum + part.value, 0))
  const text = $derived(label && `${label}: ${parts.map((part) => `${part.name} ${format(part.value)}`).join(', ')}`)
</script>

<div class="ui-split" role={text ? 'img' : undefined} aria-label={text} aria-hidden={text ? undefined : 'true'}>
  {#each parts as part, i (part.name)}
    {#if part.value > 0}<span style:flex-grow={part.value} style:--ui-series={part.color ?? seriesColor(i)} title="{part.name}: {format(part.value)}"></span>{/if}
  {/each}
  {#if rest > 0}<span class="ui-split-rest" style:flex-grow={rest}></span>{/if}
</div>
