<!-- @component Which colour is which series, in the order of the theme's `--chart-1` to `--chart-6`. -->
<script lang="ts">
  import { seriesColor } from './chart'
  import { language } from './words.svelte'

  let { names }: { names: string[] } = $props()
</script>

<ul class="ui-legend" aria-label={language.t.legend}>
  {#each names as name, i (name)}<li><span class="ui-swatch" style:--ui-series={seriesColor(i)}></span>{name}</li>{/each}
</ul>
