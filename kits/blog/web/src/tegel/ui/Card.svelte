<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:c2303c91a2b36536e00b2b5082ae5b2b7d4caa98eb4cd3a24ed62361bea0ee40 -->
<!-- @component A box for one thing. With `href` all of it is a link; `flush` lets a picture or a list reach the edges. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { href, flush = false, children }: { href?: string; flush?: boolean; children: Snippet } = $props()
</script>

<svelte:element this={href === undefined ? 'div' : 'a'} {href} class={['ui-card', flush && 'ui-card-flush']}>{@render children()}</svelte:element>
