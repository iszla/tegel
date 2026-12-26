<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:6c26285c56ef356c69a0b684b43d23b6757d92f46e5718a8057d2e2792ac48c7 -->
<!-- @component Says that there is nothing, and what to do about it. -->
<script lang="ts">
  import type { Component, Snippet } from 'svelte'
  import Icon, { type IconName } from './Icon.svelte'

  let { title, icon = 'empty', children, actions }: {
    title: string
    icon?: IconName | Component<any>
    children?: Snippet
    actions?: Snippet
  } = $props()

  const Own = $derived(typeof icon === 'string' ? undefined : icon)
</script>

<div class="ui-empty">
  {#if typeof icon === 'string'}<Icon name={icon} />{:else if Own}<Own class="ui-icon" aria-hidden="true" />{/if}
  <p class="ui-empty-title">{title}</p>
  {#if children}<div class="ui-empty-text">{@render children()}</div>{/if}
  {#if actions}<div class="ui-row">{@render actions()}</div>{/if}
</div>
