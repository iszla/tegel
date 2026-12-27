<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:8d336b95b7fc2a57595402e091be4ea736ad44f84a00ca3daeb32fc4c43a553d -->
<!--
@component
A list whose rows can be put in another order. Each row gets a handle: drag it with
the mouse or a finger, or press Space or Enter on it, move the row with the arrow keys
and press Space or Enter again. Escape puts the row back.
-->
<script lang="ts" generics="T">
  import { onDestroy, tick, type Snippet } from 'svelte'
  import type { HTMLButtonAttributes } from 'svelte/elements'
  import Icon from './Icon.svelte'
  import { language } from './words.svelte'

  let { items, key, name, onreorder, children }: {
    items: T[]
    key: (item: T) => string | number
    /** What a row is called when its moves are read out. */
    name: (item: T) => string
    /** The items in their new order, after a row was put down in another place. */
    onreorder: (items: T[]) => void
    /** Draws a row, beside its handle. */
    children: Snippet<[T]>
  } = $props()

  /** How far (px) the pointer goes before it is a drag and not a click. */
  const DRAG_DISTANCE = 4
  /** Dragging this near (px) the window's top or bottom scrolls the page. */
  const SCROLL_EDGE = 80
  const SCROLL_SPEED = 12

  interface Box { top: number; bottom: number }
  interface Drag {
    from: number
    to: number
    /** How far (px) the row is from its own place. */
    offset: number
    /** Where the rows were in the page when it began, before any was moved aside. */
    boxes: Box[]
    keyboard: boolean
  }

  const id = $props.id()
  let list: HTMLUListElement
  let drag = $state.raw<Drag | null>(null)
  let said = $state('')
  /** The pointer on a handle, which may or may not have become a drag. */
  let pointer: { id: number; index: number; startY: number; y: number } | null = null
  let frame = 0

  function lift(index: number, keyboard: boolean) {
    const boxes = Array.from(list.children, (element) => {
      const { top, bottom } = element.getBoundingClientRect()
      return { top: top + window.scrollY, bottom: bottom + window.scrollY }
    })
    drag = { from: index, to: index, offset: 0, boxes, keyboard }
    said = language.t.pickedUp(name(items[index]), index + 1, items.length)
  }

  function moveTo(to: number, offset: number) {
    if (!drag) return
    if (to !== drag.to) said = language.t.movedTo(name(items[drag.from]), to + 1, items.length)
    drag = { ...drag, to, offset }
  }

  function drop() {
    if (!drag) return
    const { from, to } = drag
    const moved = items[from]
    drag = null
    said = language.t.putDown(name(moved), to + 1, items.length)
    if (from === to) return
    const next = items.filter((_, i) => i !== from)
    next.splice(to, 0, moved)
    onreorder(next)
  }

  function cancel() {
    if (!drag) return
    said = language.t.putBack(name(items[drag.from]), drag.from + 1, items.length)
    drag = null
  }

  /** How far a row at `index` stands aside for the one being moved. */
  function shift(index: number) {
    if (!drag) return 0
    const { from, to, offset, boxes } = drag
    if (index === from) return offset
    const between = (from < index && index <= to) || (to <= index && index < from)
    if (!between) return 0
    // The space the row leaves behind: its height and the gap beside it.
    if (boxes.length < 2) return 0
    const space = from < boxes.length - 1 ? boxes[from + 1].top - boxes[from].top : boxes[from].bottom - boxes[from - 1].bottom
    return index > from ? -space : space
  }

  // Pointer

  function follow() {
    if (!drag || !pointer) return
    const { boxes, from } = drag
    const offset = pointer.y + window.scrollY - pointer.startY
    const middle = (boxes[from].top + boxes[from].bottom) / 2 + offset
    let to = from
    let nearest = Infinity
    for (const [i, box] of boxes.entries()) {
      const distance = Math.abs((box.top + box.bottom) / 2 - middle)
      if (distance < nearest) { nearest = distance; to = i }
    }
    moveTo(to, offset)
  }

  function scroll() {
    if (!drag || !pointer) return
    const above = SCROLL_EDGE - pointer.y
    const below = pointer.y - (window.innerHeight - SCROLL_EDGE)
    const by = above > 0 ? -Math.min(above, SCROLL_EDGE) : below > 0 ? Math.min(below, SCROLL_EDGE) : 0
    if (by) {
      const before = window.scrollY
      window.scrollBy({ top: (by / SCROLL_EDGE) * SCROLL_SPEED, behavior: 'instant' })
      if (window.scrollY !== before) follow()
    }
    frame = requestAnimationFrame(scroll)
  }

  function release() {
    pointer = null
    cancelAnimationFrame(frame)
  }

  type Pointer = PointerEvent & { currentTarget: HTMLElement }
  function onpointerdown(event: Pointer, index: number) {
    if (event.button !== 0 || !event.isPrimary || drag) return
    pointer = { id: event.pointerId, index, startY: event.clientY + window.scrollY, y: event.clientY }
    // Moves and the release come here, wherever the pointer goes.
    event.currentTarget.setPointerCapture(event.pointerId)
  }

  function onpointermove(event: PointerEvent) {
    if (!pointer || event.pointerId !== pointer.id) return
    pointer.y = event.clientY
    if (!drag) {
      if (Math.abs(event.clientY + window.scrollY - pointer.startY) < DRAG_DISTANCE) return
      window.getSelection()?.removeAllRanges()
      lift(pointer.index, false)
      frame = requestAnimationFrame(scroll)
    }
    follow()
  }

  function onpointerup(event: PointerEvent) {
    if (event.pointerId !== pointer?.id) return
    release()
    drop()
  }

  // Also when the capture is lost, after which no release would come.
  function onpointercancel(event: PointerEvent) {
    if (event.pointerId !== pointer?.id) return
    release()
    cancel()
  }

  // Keyboard

  function step(by: 1 | -1) {
    if (!drag) return
    const { from, boxes } = drag
    const to = Math.min(Math.max(drag.to + by, 0), items.length - 1)
    moveTo(to, to > from ? boxes[to].bottom - boxes[from].bottom : boxes[to].top - boxes[from].top)
    const { top, bottom } = boxes[to]
    const beyond = Math.min(top - window.scrollY - SCROLL_EDGE, 0) || Math.max(bottom - window.scrollY - window.innerHeight + SCROLL_EDGE, 0)
    if (beyond) window.scrollBy({ top: beyond, behavior: 'instant' })
  }

  async function onkeydown(event: KeyboardEvent & { currentTarget: HTMLElement }, index: number) {
    const handle = event.currentTarget
    if (!drag) {
      if (event.key !== ' ' && event.key !== 'Enter') return
      event.preventDefault()
      if (!event.repeat) lift(index, true)
      return
    }
    if (!drag.keyboard) return
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      step(event.key === 'ArrowDown' ? 1 : -1)
    } else if (event.key === ' ' || event.key === 'Enter' || event.key === 'Tab') {
      event.preventDefault()
      if (event.repeat) return
      drop()
      // Moving the row in the page took the focus from its handle.
      await tick()
      handle.focus()
    }
  }

  const escape = (event: KeyboardEvent) => {
    if (event.key !== 'Escape' || !drag) return
    event.preventDefault()
    release()
    cancel()
  }

  onDestroy(() => cancelAnimationFrame(frame))

  const handle = (index: number): HTMLButtonAttributes => ({
    type: 'button',
    'aria-describedby': `${id}-help`,
    'aria-pressed': drag?.from === index || undefined,
    onpointerdown: (event) => onpointerdown(event, index),
    onpointermove,
    onpointerup,
    onpointercancel,
    onlostpointercapture: onpointercancel,
    onkeydown: (event) => void onkeydown(event, index),
    onblur: () => { if (drag?.keyboard) cancel() },
  })
</script>

<svelte:window onkeydown={escape} />

<ul bind:this={list} class="ui-sortable">
  {#each items as item, i (key(item))}
    {const moved = $derived(shift(i))}
    <li
      class={{ 'ui-sortable-moving': drag?.from === i }}
      style:transform={moved ? `translateY(${moved}px)` : undefined}
      style:transition={drag && (drag.keyboard || drag.from !== i) ? 'transform 200ms ease' : undefined}
    >
      <button {...handle(i)} class="ui-button ui-button-ghost ui-button-square ui-button-sm ui-handle" aria-label={language.t.move(name(item))}><Icon name="grip" /></button>
      <div class="ui-sortable-row">{@render children(item)}</div>
    </li>
  {/each}
</ul>
<div id="{id}-help" hidden>{language.t.moveHelp}</div>
<div role="status" aria-live="assertive" class="ui-hidden">{said}</div>
