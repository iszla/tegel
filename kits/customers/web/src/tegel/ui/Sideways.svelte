<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:29475ee58b655e605987d0d2afcc5462bb063b65afb4234ee7feae04451610fa -->
<!--
@component
A scrollbar for the element with the id `controls`, which stays at the bottom of the window so that
something taller than the window can be scrolled sideways from anywhere. Drawn here, as a
native one is hidden where the system lays them over the page. `DataTable` has it when it is `wide`.
-->
<script lang="ts">
  import { language } from './words.svelte'

  let { controls, label = language.t.sideways }: { controls: string; label?: string } = $props()

  const STEP = 80
  type Pointer = PointerEvent & { currentTarget: HTMLElement }

  let left = $state(0)
  let view = $state(0)
  let content = $state(0)
  let drag: { x: number; left: number } | undefined
  const most = $derived(content - view)
  const target = () => document.getElementById(controls)

  $effect(() => {
    const element = target()
    if (!element) return
    const update = () => { left = element.scrollLeft; view = element.clientWidth; content = element.scrollWidth }
    update()
    element.addEventListener('scroll', update, { passive: true })
    const watch = new ResizeObserver(update)
    watch.observe(element)
    if (element.firstElementChild) watch.observe(element.firstElementChild)
    return () => { element.removeEventListener('scroll', update); watch.disconnect() }
  })

  function scrollTo(to: number) {
    const element = target()
    if (element) element.scrollLeft = Math.min(most, Math.max(0, to))
  }
  function onpointerdown(event: Pointer) {
    if (event.button !== 0) return
    const track = event.currentTarget.getBoundingClientRect()
    const at = ((event.clientX - track.left) / track.width) * content
    // A press beside the thumb brings its middle there. Either way it can be dragged on.
    if (at < left || at > left + view) scrollTo(at - view / 2)
    drag = { x: event.clientX, left: target()?.scrollLeft ?? 0 }
    event.currentTarget.setPointerCapture(event.pointerId)
  }
  function onpointermove(event: Pointer) {
    if (drag) scrollTo(drag.left + ((event.clientX - drag.x) * content) / event.currentTarget.getBoundingClientRect().width)
  }
  const stop = () => { drag = undefined }
  function onkeydown(event: KeyboardEvent) {
    const to = { ArrowLeft: left - STEP, ArrowRight: left + STEP, Home: 0, End: most }[event.key]
    if (to === undefined) return
    event.preventDefault()
    scrollTo(to)
  }
</script>

{#if most > 1}
  <div class="ui-sideways">
    <div role="scrollbar" aria-label={label} aria-controls={controls} aria-orientation="horizontal" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round((left / most) * 100)} tabindex="0"
      {onpointerdown} {onpointermove} onpointerup={stop} onpointercancel={stop} {onkeydown}>
      <span style:left="{(left / content) * 100}%" style:width="{(view / content) * 100}%"></span>
    </div>
  </div>
{/if}
