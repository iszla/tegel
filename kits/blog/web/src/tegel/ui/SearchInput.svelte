<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:6b7ae15b02099514f3dff5f958910ef30ea774dcc10f100b69b593a4d5f10b14 -->
<!-- @component A search field. `onsearch` gets the text once nothing was typed for a moment, or at once on Enter and when it is cleared. -->
<script lang="ts">
  import { onDestroy } from 'svelte'
  import type { HTMLInputAttributes } from 'svelte/elements'
  import Button from './Button.svelte'
  import Icon from './Icon.svelte'
  import Input from './Input.svelte'
  import { language } from './words.svelte'

  let { value = $bindable(''), element = $bindable(), label, onsearch, wait = 250, placeholder, ...rest }: {
    value?: string
    element?: HTMLInputElement
    label?: string
    onsearch?: (text: string) => void
    /** How long (ms) nothing has to be typed. */
    wait?: number
  } & Omit<HTMLInputAttributes, 'value' | 'type'> = $props()

  let timer: ReturnType<typeof setTimeout> | undefined
  let last = value
  // Something else changed the text: that isn't searched for, but what is typed after it is.
  $effect(() => { const now = value; if (!timer) last = now })
  function tell() {
    clearTimeout(timer)
    timer = undefined
    if (value === last) return
    last = value
    onsearch?.(value)
  }
  function type(text: string) {
    value = text
    clearTimeout(timer)
    timer = setTimeout(tell, wait)
  }
  onDestroy(() => clearTimeout(timer))
</script>

<div class="ui-control" role="search">
  <span class="ui-control-start"><Icon name="search" /></span>
  <Input
    bind:element bind:value={() => value, type} type="search" enterkeyhint="search" autocomplete="off" spellcheck={false}
    aria-label={label ?? language.t.search} placeholder={placeholder ?? `${label ?? language.t.search}…`}
    onkeydown={(event) => { if (event.key === 'Enter') tell() }} {...rest}
  />
  {#if value}<Button variant="ghost" square aria-label={language.t.clear} onclick={() => { value = ''; tell(); element?.focus() }}><Icon name="x" /></Button>{/if}
</div>
