<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:2087d2a8a197ecf33f4748c48b9c817a674cb414eb25f7aab1291dc7a26959ca -->
<!--
@component
A button, or a link that looks like one with `href`. `square` is for an icon
alone and needs an `aria-label`. One that turns something on and off says
which with `aria-pressed`. While `busy` it can't be pressed, but keeps the focus.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { HTMLAnchorAttributes, HTMLButtonAttributes } from 'svelte/elements'
  import Icon from './Icon.svelte'

  let { variant = 'plain', small = false, square = false, busy = false, href, type = 'button', class: extra, children, onclick, ...rest }: {
    variant?: 'plain' | 'primary' | 'danger' | 'ghost'
    small?: boolean
    square?: boolean
    busy?: boolean
    href?: string
    children?: Snippet
  } & Omit<HTMLButtonAttributes, 'children'> & Pick<HTMLAnchorAttributes, 'target' | 'rel' | 'download'> = $props()

  const look = $derived(['ui-button', variant !== 'plain' && `ui-button-${variant}`, small && 'ui-button-sm', square && 'ui-button-square', extra])
  const press: typeof onclick = (event) => {
    if (busy) event.preventDefault()
    else onclick?.(event)
  }
</script>

{#if href !== undefined}
  <a {href} class={look} onclick={onclick as unknown as HTMLAnchorAttributes['onclick']} {...rest as HTMLAnchorAttributes}>{@render children?.()}</a>
{:else}
  <button {type} class={look} aria-disabled={busy || undefined} aria-busy={busy || undefined} onclick={press} {...rest}>
    {#if busy}<Icon name="spinner" />{/if}
    {#if !(busy && square)}{@render children?.()}{/if}
  </button>
{/if}
