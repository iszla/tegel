<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:a5896895fd7084884c17251e5cf7bbd9eeb1304c9473cb503d4ca290582cc2d3 -->
<!--
@component
One thing from a list or a board, at the side of the page. The page stays in
use, so that another can be opened in its place. On a narrow screen it covers
the page. Escape closes it, except in a field. Render it when there is
something to show, such as when the address says what.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from './Button.svelte'
  import Icon from './Icon.svelte'
  import { language } from './words.svelte'

  let { title, onclose, head, children }: {
    /** What it is, for who can't see it: the content has the heading. */
    title: string
    onclose: () => void
    /** At its top, before the cross. */
    head?: Snippet
    children: Snippet
  } = $props()

  let panel: HTMLDialogElement

  // Beside the page when there is room, over it when there isn't.
  function show(dialog: HTMLDialogElement) {
    const before = document.activeElement
    const narrow = window.matchMedia?.('(max-width: 59.99rem)')
    const open = () => {
      dialog.close()
      if (narrow?.matches) dialog.showModal()
      else dialog.show()
      dialog.focus({ preventScroll: true })
    }
    open()
    narrow?.addEventListener('change', open)
    return () => {
      narrow?.removeEventListener('change', open)
      dialog.close()
      if (before instanceof HTMLElement && before.isConnected && (!document.activeElement || document.activeElement === document.body)) before.focus()
    }
  }

  function onkeydown(event: KeyboardEvent) {
    if (event.key !== 'Escape' || event.defaultPrevented) return
    const target = event.target as Element
    const dialog = target.closest?.('dialog')
    if (dialog && dialog !== panel) return
    if (target.closest?.('input, textarea, select, [contenteditable]') || document.querySelector('[popover="auto"]:popover-open')) return
    event.preventDefault()
    onclose()
  }
</script>

<svelte:window {onkeydown} />

<dialog bind:this={panel} {@attach show} class="ui-panel" tabindex="-1" aria-label={title} oncancel={(event) => { if (event.target === panel) event.preventDefault() }}>
  <div class="ui-panel-head">
    <div class="ui-row">{@render head?.()}</div>
    <Button variant="ghost" square aria-label={language.t.close} onclick={onclose}><Icon name="x" /></Button>
  </div>
  <div class="ui-panel-body">{@render children()}</div>
</dialog>
