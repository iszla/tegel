<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:83e14483e96cfac2759c23ee324ad97e7737fce4d4ba5d73c5988b85d69252d3 -->
<!-- @component A page's heading, with its buttons as content. -->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon from './Icon.svelte'

  let { title, sub, back, children }: {
    title: string
    sub?: string | Snippet
    /** The page above this one. */
    back?: { href: string; label: string }
    children?: Snippet
  } = $props()
</script>

<header class="ui-page-head">
  <div class="ui-page-head-text">
    {#if back}<a class="ui-page-head-back" href={back.href}><Icon name="left" />{back.label}</a>{/if}
    <h1>{title}</h1>
    {#if sub}<div class="ui-page-head-sub">{#if typeof sub === 'string'}{sub}{:else}{@render sub()}{/if}</div>{/if}
  </div>
  {#if children}<div class="ui-row">{@render children()}</div>{/if}
</header>
