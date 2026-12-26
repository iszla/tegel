<!-- @component A box for one thing. With `href` all of it is a link; `flush` lets a picture or a list reach the edges. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { href, flush = false, children }: { href?: string; flush?: boolean; children: Snippet } = $props()
</script>

<svelte:element this={href === undefined ? 'div' : 'a'} {href} class={['ui-card', flush && 'ui-card-flush']}>{@render children()}</svelte:element>
