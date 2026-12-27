// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:5f8d235f5b2ca5678686ac24d2fcb84e8cb9de8fcc2d276778ffcae2962a5293
/** For an {@attach} on a bar at the bottom of the window: messages are shown above it. */
export function bar(element: HTMLElement) {
  const { style } = document.documentElement
  const measure = () => style.setProperty('--ui-bar', `${element.offsetHeight + 8}px`)
  measure()
  const watch = new ResizeObserver(measure)
  watch.observe(element)
  return () => { watch.disconnect(); style.removeProperty('--ui-bar') }
}
