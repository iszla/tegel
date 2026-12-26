<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:08b22057b2116902451037a7ed0047a33364c4557b5c64eff603ca6f403b09c5 -->
<!--
@component
A button that opens a list of things to do: `MenuItem`s, with <hr> between
groups. The arrow keys, Home, End and first letters go through them.
-->
<script lang="ts">
  import { tick, type Snippet } from 'svelte'
  import type { PlaceOptions } from './popup'
  import { provideMenu } from './menu'
  import Popover from './Popover.svelte'

  let { button, label, variant = 'plain', small = false, square = false, align, children: content }: {
    button: Snippet | string
    label?: string
    variant?: 'plain' | 'primary' | 'danger' | 'ghost'
    small?: boolean
    square?: boolean
    align?: PlaceOptions['align']
    children: Snippet
  } = $props()

  let open = $state(false)
  let list = $state<HTMLElement>()
  let closePanel = () => {}
  provideMenu(() => closePanel())

  const items = () => [...(list?.querySelectorAll<HTMLElement>('[role^="menuitem"]:not([aria-disabled="true"])') ?? [])]
  let from: 'first' | 'last' = 'first'
  $effect(() => {
    if (!open) return
    // Once the panel is shown: nothing hidden can have the focus.
    void tick().then(() => { items().at(from === 'first' ? 0 : -1)?.focus(); from = 'first' })
  })

  function onkeydown(event: KeyboardEvent) {
    const all = items()
    const at = all.indexOf(document.activeElement as HTMLElement)
    let to: HTMLElement | undefined
    if (event.key === 'ArrowDown') to = all[(at + 1) % all.length]
    else if (event.key === 'ArrowUp') to = all.at(at <= 0 ? -1 : at - 1)
    else if (event.key === 'Home') to = all[0]
    else if (event.key === 'End') to = all.at(-1)
    else if (event.key === 'Tab') { closePanel(); return }
    else if (event.key.length === 1 && event.key !== ' ' && !event.ctrlKey && !event.metaKey && !event.altKey) {
      const letter = event.key.toLowerCase()
      to = [...all.slice(at + 1), ...all.slice(0, at + 1)].find((item) => item.textContent?.trim().toLowerCase().startsWith(letter))
    } else return
    event.preventDefault()
    to?.focus()
  }
  function onbuttonkeydown(event: KeyboardEvent) {
    if (open || (event.key !== 'ArrowDown' && event.key !== 'ArrowUp')) return
    event.preventDefault()
    from = event.key === 'ArrowUp' ? 'last' : 'first'
    open = true
  }
</script>

<Popover bind:open {button} {label} {variant} {small} {square} {align} role="menu" panelClass="ui-menu" onpanelkeydown={onkeydown} {onbuttonkeydown}>
  {#snippet children(close)}
    <div role="presentation" {@attach (element: HTMLElement) => { list = element; closePanel = close }}>{@render content()}</div>
  {/snippet}
</Popover>
