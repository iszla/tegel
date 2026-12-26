<!-- @component Which colour is which series, in the order of the theme's `--chart-1` to `--chart-6`, or with colours of their own. -->
<script lang="ts">
  import { seriesColor } from './chart'
  import { language } from './words.svelte'

  let { names }: { names: (string | { name: string; color: string })[] } = $props()

  const items = $derived(names.map((item, i) => (typeof item === 'string' ? { name: item, color: seriesColor(i) } : item)))
</script>

<ul class="ui-legend" aria-label={language.t.legend}>
  {#each items as { name, color } (name)}<li><span class="ui-swatch" style:--ui-series={color}></span>{name}</li>{/each}
</ul>
