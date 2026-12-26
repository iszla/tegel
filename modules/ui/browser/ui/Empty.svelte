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
