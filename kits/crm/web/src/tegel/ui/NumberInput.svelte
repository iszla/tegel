<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:1a5c5c33484ff116f83e9663b25735bebf850744f1e9adc1b44be53d870fd348 -->
<!--
@component
A number, written as in the reader's language: "1 234,5" or "1,234.5". The
arrow keys change it by `step`. `value` is undefined while it is empty or isn't a number.
-->
<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'
  import Input from './Input.svelte'
  import { parseNumber } from './number'
  import { language } from './words.svelte'

  let { value = $bindable(), min = -Infinity, max = Infinity, step = 1, decimals = 6, after, class: extra, ...rest }: {
    value?: number
    min?: number
    max?: number
    step?: number
    /** At most this many are kept. */
    decimals?: number
    after?: string
  } & Omit<HTMLInputAttributes, 'value' | 'min' | 'max' | 'step' | 'type'> = $props()

  /** What is being typed; the number itself is shown otherwise. */
  let typed = $state<string>()
  let element = $state<HTMLInputElement>()

  const tidy = (n: number) => Math.min(max, Math.max(min, Number(n.toFixed(decimals))))
  const shown = $derived(typed ?? (value === undefined ? '' : language.number(value, { maximumFractionDigits: decimals })))
  const wrong = $derived(typed !== undefined && typed.trim() !== '' && parseNumber(typed, language.locale) === undefined)
  $effect(() => element?.setCustomValidity(wrong ? language.t.notANumber : ''))

  function type(text: string) {
    typed = text
    const n = parseNumber(text, language.locale)
    value = n === undefined ? undefined : Number(n.toFixed(decimals))
  }
  function done() {
    if (wrong) return
    typed = undefined
    if (value !== undefined) value = tidy(value)
  }
  function onkeydown(event: KeyboardEvent) {
    if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return
    event.preventDefault()
    typed = undefined
    value = tidy((value ?? 0) + (event.key === 'ArrowUp' ? step : -step))
  }
</script>

<Input
  bind:element bind:value={() => shown, type} {after} type="text" inputmode={decimals ? 'decimal' : 'numeric'} autocomplete="off"
  class={['ui-input-end', extra]} onblur={done} {onkeydown} {...(wrong ? { 'aria-invalid': true } : {})} {...rest}
/>
