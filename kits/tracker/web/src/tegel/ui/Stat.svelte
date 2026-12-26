<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:4e63b9c66eab50cd444eaddbd76ae06f71fbd006cc2392b75ab3b9f937ce1862 -->
<!-- @component A number that matters, with its name; with `href` all of it leads to more. Several go in an element with the class `ui-stats`. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { label, value, sub, href, tone }: { label: string; value: string; sub?: string | Snippet; href?: string; /** For one that asks for something. */ tone?: 'ok' | 'warn' | 'bad' } = $props()
</script>

<svelte:element this={href === undefined ? 'div' : 'a'} {href} class={['ui-stat', tone && `ui-tone-${tone}`]}>
  <span class="ui-stat-label">{label}</span>
  <span class="ui-stat-value">{value}</span>
  {#if sub}<span class="ui-stat-sub">{#if typeof sub === 'string'}{sub}{:else}{@render sub()}{/if}</span>{/if}
</svelte:element>
