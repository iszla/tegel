<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:081b42cc7e3bf951be4bd0281a15bd23111054a1865dafafcfaf4d7953361038 -->
<!--
@component
A button and the panel it opens. The panel is above everything, dialogs too,
and closes on Escape or a press outside. `button` is what the button shows;
`label` names it when that is an icon.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from './Button.svelte'
  import { showAt, type PlaceOptions } from './popup'

  let { open = $bindable(false), button, label, variant = 'plain', small = false, square = false, align, role = 'dialog', panelLabel, panelClass, onpanelkeydown, onbuttonkeydown, children }: {
    open?: boolean
    button: Snippet | string
    label?: string
    variant?: 'plain' | 'primary' | 'danger' | 'ghost'
    small?: boolean
    square?: boolean
    align?: PlaceOptions['align']
    role?: 'dialog' | 'menu'
    /** What the panel is called; as the button by default. */
    panelLabel?: string
    panelClass?: string
    onpanelkeydown?: (event: KeyboardEvent & { currentTarget: HTMLElement }) => void
    onbuttonkeydown?: (event: KeyboardEvent) => void
    children: Snippet<[close: () => void]>
  } = $props()

  const id = $props.id()

  const anchor = () => document.getElementById(`${id}-button`)!
  function close() {
    if (document.getElementById(id)?.contains(document.activeElement)) anchor().focus()
    open = false
  }
</script>

<!-- With popovertarget the browser knows that a press on the button isn't one outside the panel. -->
<Button id="{id}-button" {variant} {small} {square} aria-label={label} aria-haspopup={role} aria-expanded={open} aria-controls={open ? id : undefined} popovertarget={id}
  onclick={(event: MouseEvent) => { event.preventDefault(); if (open) close(); else open = true }} onkeydown={onbuttonkeydown}>
  {#if typeof button === 'string'}{button}{:else}{@render button()}{/if}
</Button>
{#if open}
  <div {id} popover="auto" {role} tabindex="-1" aria-label={panelLabel} aria-labelledby={panelLabel ? undefined : `${id}-button`} class={['ui-pop', panelClass]}
    {@attach (panel) => showAt(panel, anchor(), { align })}
    onbeforetoggle={(event) => { if (event.newState === 'closed') close() }}
    onkeydown={onpanelkeydown}>
    {@render children(close)}
  </div>
{/if}
