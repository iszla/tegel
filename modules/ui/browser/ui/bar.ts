/** For an {@attach} on a bar at the bottom of the window: messages are shown above it. */
export function bar(element: HTMLElement) {
  const { style } = document.documentElement
  const measure = () => style.setProperty('--ui-bar', `${element.offsetHeight + 8}px`)
  measure()
  const watch = new ResizeObserver(measure)
  watch.observe(element)
  return () => { watch.disconnect(); style.removeProperty('--ui-bar') }
}
