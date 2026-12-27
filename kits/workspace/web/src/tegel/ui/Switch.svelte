<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:169fedb3843831b82c6adc8bed526c061028920fb51ccd560a62974e69de562f -->
<!--
@component
Turns something on or off at once. With `onchange` it shows what `checked`
says and nothing else, so that a change which was refused is never shown.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { checked = $bindable(false), onchange, disabled, help, children }: {
    checked?: boolean
    onchange?: (wanted: boolean) => void
    disabled?: boolean
    help?: string
    children: Snippet
  } = $props()

  const id = $props.id()
  function change(event: Event & { currentTarget: HTMLInputElement }) {
    const wanted = event.currentTarget.checked
    if (!onchange) { checked = wanted; return }
    // The browser has moved it already.
    event.currentTarget.checked = checked
    onchange(wanted)
  }
</script>

<label class="ui-check">
  <input type="checkbox" role="switch" {checked} {disabled} aria-describedby={help ? id : undefined} onchange={change} />
  <span class="ui-check-text"><span>{@render children()}</span>{#if help}<span {id} class="ui-field-help">{help}</span>{/if}</span>
</label>
