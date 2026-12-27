<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:e3011cc21e2b0cca9decfbaa2c6c79d1819e43ad482fbbef60e7c671b8fec14c -->
<!-- @component Something to do in a `Menu`, or with `href` somewhere to go. With `checked` it is on or off, and the menu stays open. -->
<script lang="ts">
  import type { Component, Snippet } from 'svelte'
  import Icon, { type IconName } from './Icon.svelte'
  import { useMenu } from './menu'

  let { href, icon, checked, danger = false, disabled = false, hint, onclick, children }: {
    href?: string
    icon?: IconName | Component<any>
    checked?: boolean
    danger?: boolean
    disabled?: boolean
    hint?: string
    onclick?: () => void
    children: Snippet
  } = $props()

  const close = useMenu()
  const Own = $derived(typeof icon === 'string' ? undefined : icon)

  function choose() {
    if (disabled) return
    // Closed first: what it opens, such as a dialog, should get the focus.
    if (checked === undefined) close()
    onclick?.()
  }
</script>

{#snippet content()}
  {#if checked !== undefined}<Icon name="check" class="ui-item-check" />{/if}
  {#if typeof icon === 'string'}<Icon name={icon} />{:else if Own}<Own class="ui-icon" aria-hidden="true" />{/if}
  <span class="ui-item-text">{@render children()}</span>
  {#if hint}<span class="ui-item-hint">{hint}</span>{/if}
{/snippet}

{#if href !== undefined && !disabled}
  <!-- Closes after the browser has followed the link. -->
  <a {href} role="menuitem" tabindex="-1" class={['ui-item', danger && 'ui-item-danger']} onclick={() => { onclick?.(); setTimeout(close) }}>{@render content()}</a>
{:else}
  <button type="button" role={checked === undefined ? 'menuitem' : 'menuitemcheckbox'} aria-checked={checked} aria-disabled={disabled || undefined} tabindex="-1" class={['ui-item', danger && 'ui-item-danger']} onclick={choose}>{@render content()}</button>
{/if}
