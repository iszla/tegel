<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:9b899e4d9f2e4c04095390408519c5fdb35eff63f1e8e1227ecadc303610874c -->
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
