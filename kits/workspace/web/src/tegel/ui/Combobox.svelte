<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:552ae83727c7bde7751b6221f4cc5088596c198b501db3d72968901dda1b05c2 -->
<!--
@component
A field with suggestions, from `options` or, for a long list, from `search`.
One of them has to be chosen, unless `free` lets any text be the value.
-->
<script lang="ts" module>
  export interface Option { value: string; label: string; hint?: string }
</script>

<script lang="ts">
  import { onDestroy } from 'svelte'
  import type { HTMLInputAttributes } from 'svelte/elements'
  import Icon from './Icon.svelte'
  import Input from './Input.svelte'
  import { showAt } from './popup'
  import { language } from './words.svelte'

  let { value = $bindable(''), options = [], search, text, free = false, wait = 200, onchange, ...rest }: {
    value?: string
    options?: (string | Option)[]
    /** Finds the suggestions for a text. */
    search?: (text: string) => Promise<(string | Option)[]>
    /** What a `value` from the start is called, when `options` doesn't tell. */
    text?: string
    free?: boolean
    wait?: number
    onchange?: (value: string) => void
  } & Omit<HTMLInputAttributes, 'value' | 'onchange' | 'type'> = $props()

  const id = $props.id()
  const full = (option: string | Option): Option => (typeof option === 'string' ? { value: option, label: option } : option)

  let element = $state<HTMLInputElement>()
  let open = $state(false)
  /** What is being typed; the chosen one's name is shown otherwise. */
  let typed = $state<string>()
  let active = $state(-1)
  let found = $state.raw<Option[]>([])
  let status = $state<'busy' | 'failed'>()
  let chosen = $state.raw<Option>()
  let asked = 0
  let timer: ReturnType<typeof setTimeout> | undefined

  const known = $derived(options.map(full))
  const name = $derived(value === '' ? '' : (chosen?.value === value ? chosen : known.find((option) => option.value === value))?.label ?? text ?? value)
  const list = $derived.by(() => {
    if (search) return found
    const words = (typed ?? '').toLocaleLowerCase().split(/\s+/).filter(Boolean)
    return known.filter(({ label, hint = '' }) => words.every((word) => `${label} ${hint}`.toLocaleLowerCase().includes(word))).slice(0, 50)
  })

  function ask(what: string, after: number) {
    clearTimeout(timer)
    if (!search) return
    const ask = ++asked
    status = 'busy'
    timer = setTimeout(async () => {
      try {
        const answer = (await search(what)).map(full)
        if (ask !== asked) return
        found = answer
        status = undefined
        if (!free && what && answer.length) active = 0
      } catch {
        if (ask === asked) { found = []; status = 'failed' }
      }
    }, after)
  }
  onDestroy(() => { clearTimeout(timer); asked++ })

  function show() {
    if (open) return
    open = true
    active = -1
    ask(typed ?? '', 0)
  }
  function onclick() {
    if (open) return
    show()
    // What is typed takes the place of the chosen one, not of its end.
    element?.select()
  }
  function hide() {
    open = false
    active = -1
  }
  function set(next: string) {
    if (next === value) return
    value = next
    onchange?.(next)
  }
  function choose(option: Option) {
    chosen = option
    set(option.value)
    typed = undefined
    hide()
  }
  function type(next: string) {
    typed = next
    open = true
    active = !free && next && !search && list.length ? 0 : -1
    ask(next, wait)
    if (free) set(next)
  }
  function onkeydown(event: KeyboardEvent) {
    if (event.isComposing) return
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      if (!open) { show(); return }
      if (!list.length) return
      active = event.key === 'ArrowDown' ? (active + 1) % list.length : (active <= 0 ? list.length : active) - 1
      document.getElementById(`${id}-${active}`)?.scrollIntoView({ block: 'nearest' })
    } else if (event.key === 'Enter' && open) {
      // The form isn't sent by the key that chooses.
      event.preventDefault()
      if (list[active]) choose(list[active])
      else if (free) { typed = undefined; hide() }
    } else if (event.key === 'Escape' && open) {
      event.preventDefault()
      if (!free) typed = undefined
      hide()
    }
  }
  function onblur() {
    // An emptied field has no value; half a word doesn't change it.
    if (!free && typed?.trim() === '') set('')
    typed = undefined
    hide()
  }
</script>

<div class="ui-control">
  <Input bind:element bind:value={() => typed ?? name, type} role="combobox" autocomplete="off" spellcheck={false}
    aria-expanded={open} aria-autocomplete="list" aria-controls={open ? `${id}-list` : undefined} aria-activedescendant={open && active >= 0 ? `${id}-${active}` : undefined}
    {onclick} {onkeydown} {onblur} {...rest} />
  {#if !free}<span class="ui-control-end"><Icon name={status === 'busy' && open ? 'spinner' : 'down'} /></span>{/if}
</div>
{#if open && (list.length || !free)}
  <!-- Keeps the focus in the field, so the list is still there for the click. -->
  <div popover="manual" role="presentation" class="ui-pop ui-list-pop" onmousedown={(event) => event.preventDefault()} {@attach (panel) => showAt(panel, element!, { align: 'start', match: true })}>
    <div id="{id}-list" role="listbox" aria-label={rest['aria-label'] ?? language.t.results}>
      {#each list as option, i (option.value)}
        <!-- svelte-ignore a11y_click_events_have_key_events (the field has the keys) -->
        <div id="{id}-{i}" role="option" tabindex="-1" aria-selected={option.value === value} data-active={i === active} class="ui-item" onclick={() => choose(option)}>
          <span class="ui-item-text">{option.label}</span>
          {#if option.hint}<span class="ui-item-hint">{option.hint}</span>{/if}
          <Icon name="check" class="ui-item-check" />
        </div>
      {/each}
    </div>
    {#if !list.length}<p class="ui-list-note" role="status">{status === 'busy' ? language.t.loading : status === 'failed' ? language.t.searchFailed : language.t.noMatches}</p>{/if}
  </div>
{/if}
