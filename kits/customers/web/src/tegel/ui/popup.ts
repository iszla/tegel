// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:7c6980f98ccee1ce77e4acb1edb36ead10583e2deb33656588381cc866eb986c
export interface PlaceOptions {
  /** Which edges line up. By default the side of the window the anchor is on. */
  align?: 'start' | 'end' | 'center'
  /** Distance (px) to the anchor. */
  gap?: number
  /** At least as wide as the anchor. */
  match?: boolean
}

const MARGIN = 8

/** Where a panel goes: below its anchor, or above when there is more room, and never outside the window. */
export function resolvePlace(anchor: { left: number; right: number; top: number; bottom: number }, panel: { width: number; height: number }, view: { width: number; height: number }, { align, gap = 4 }: PlaceOptions = {}) {
  const middle = (anchor.left + anchor.right) / 2
  const side = align ?? (middle > view.width / 2 ? 'end' : 'start')
  const wanted = side === 'start' ? anchor.left : side === 'end' ? anchor.right - panel.width : middle - panel.width / 2
  const left = Math.max(MARGIN, Math.min(wanted, view.width - MARGIN - panel.width))
  const below = view.height - MARGIN - anchor.bottom - gap
  const above = anchor.top - gap - MARGIN
  const up = panel.height > below && above > below
  const room = Math.max(up ? above : below, 80)
  const height = Math.min(panel.height, room)
  return { left, top: up ? anchor.top - gap - height : anchor.bottom + gap, room }
}

/**
 * Shows an element with `popover` above everything and keeps it at `anchor`
 * while the page scrolls or changes. For an {@attach}: returns what ends it.
 */
export function showAt(panel: HTMLElement, anchor: Element, options: PlaceOptions = {}) {
  const place = () => {
    const at = anchor.getBoundingClientRect()
    panel.style.maxHeight = ''
    if (options.match) panel.style.minWidth = `${at.width}px`
    const { left, top, room } = resolvePlace(at, { width: panel.offsetWidth, height: panel.offsetHeight }, { width: document.documentElement.clientWidth, height: window.innerHeight }, options)
    panel.style.left = `${left}px`
    panel.style.top = `${top}px`
    panel.style.maxHeight = `${room}px`
  }
  // Its own list scrolling doesn't move it.
  const scrolled = (event: Event) => { if (!panel.contains(event.target as Node)) place() }
  panel.showPopover()
  place()
  const sizes = new ResizeObserver(place)
  sizes.observe(panel)
  sizes.observe(anchor)
  window.addEventListener('resize', place)
  window.addEventListener('scroll', scrolled, { capture: true, passive: true })
  return () => {
    sizes.disconnect()
    window.removeEventListener('resize', place)
    window.removeEventListener('scroll', scrolled, { capture: true })
  }
}
