<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:08c79cc8b01a353f4e3da2d9a8326905444c1be27a2bb8ac37f9024a8af1ed16 -->
<!-- @component Says what the control inside does, when the pointer rests on it and on keyboard focus. Nothing in it should be needed: a finger can't reach it. -->
<script lang="ts">
  import { onDestroy, type Snippet } from 'svelte'
  import { showAt } from './popup'

  let { text, children }: { text: string; children: Snippet } = $props()

  const id = $props.id()
  let host = $state<HTMLElement>()
  let shown = $state(false)
  let timer: ReturnType<typeof setTimeout> | undefined

  const control = () => host?.querySelector<HTMLElement>('button, a[href], input, select, textarea, [tabindex]')
  function show(after: number) {
    clearTimeout(timer)
    timer = setTimeout(() => { shown = true }, after)
  }
  function hide() {
    clearTimeout(timer)
    shown = false
  }
  onDestroy(() => clearTimeout(timer))

  // An icon button has the text as its name already, and it needn't be said twice.
  $effect(() => {
    const element = control()
    if (!element || element.getAttribute('aria-label') === text) return
    const before = element.getAttribute('aria-describedby')
    element.setAttribute('aria-describedby', [before, id].filter(Boolean).join(' '))
    return () => { if (before) element.setAttribute('aria-describedby', before); else element.removeAttribute('aria-describedby') }
  })
</script>

<svelte:document onkeydown={(event) => { if (shown && event.key === 'Escape') hide() }} />

<!-- svelte-ignore a11y_no_static_element_interactions (only watches the control inside) -->
<span bind:this={host} class="ui-tip"
  onpointerenter={(event) => { if (event.pointerType !== 'touch') show(500) }} onpointerleave={hide} onpointerdown={hide}
  onfocusin={(event) => { if ((event.target as Element).matches(':focus-visible')) show(0) }} onfocusout={hide}>
  {@render children()}
  <span {id} hidden>{text}</span>
  {#if shown}
    <span popover="manual" role="tooltip" class="ui-pop ui-tip-text" aria-hidden="true" {@attach (tip) => showAt(tip, control() ?? host!, { align: 'center', gap: 6 })}>{text}</span>
  {/if}
</span>
