<!-- @component A number that matters, with its name. Several go in an element with the class `ui-stats`. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { label, value, sub }: { label: string; value: string; sub?: string | Snippet } = $props()
</script>

<div class="ui-stat">
  <span class="ui-stat-label">{label}</span>
  <span class="ui-stat-value">{value}</span>
  {#if sub}<span class="ui-stat-sub">{#if typeof sub === 'string'}{sub}{:else}{@render sub()}{/if}</span>{/if}
</div>
