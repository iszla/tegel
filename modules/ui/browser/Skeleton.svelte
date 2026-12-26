<!-- @component Stands where something is on its way: lines of text, or with `height` one block. One for each page or section, not for each row. -->
<script lang="ts">
  import { language } from './words.svelte'

  let { lines = 3, height, label }: { lines?: number; height?: string; label?: string } = $props()
</script>

<div role="status" class="ui-skeleton">
  <b class="ui-hidden">{label ?? language.t.loading}</b>
  {#each { length: height ? 1 : lines } as _, i (i)}<span style:height></span>{/each}
</div>
