<!-- @component What there is to know about one thing: a `Fact` for each. The names are above their values when it is narrow. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { children }: { children: Snippet } = $props()
</script>

<div class="ui-facts"><dl>{@render children()}</dl></div>
