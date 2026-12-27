<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:fca009984556ec16a3420028c16f3944469e1b0238f56eabd4810967b4af5417 -->
<!--
@component
Searches everything, over the page. `search` finds the hits, which are shown
under their `group`s in the order they come. `picture` is for more than an icon beside a hit. Open it with a shortcut: see shortcuts.ts.
-->
<script lang="ts" module>
  import type { Component } from 'svelte'
  import type { IconName } from './Icon.svelte'

  export interface Hit {
    label: string
    hint?: string
    group?: string
    icon?: IconName | Component<any>
    /** Where it leads, or what it does. */
    href?: string
    run?: () => void
  }
</script>

<script lang="ts" generics="H extends Hit">
  import { tick, type Snippet } from 'svelte'
  import Icon from './Icon.svelte'
  import { modal } from './modal'
  import { language } from './words.svelte'

  let { open = $bindable(false), search, label, picture, wait = 150 }: {
    open?: boolean
    search: (text: string) => H[] | Promise<H[]>
    label?: string
    /** What is beside a hit, instead of its `icon`. */
    picture?: Snippet<[H]>
    wait?: number
  } = $props()

  const id = $props.id()
  let text = $state('')
  let hits = $state.raw<H[]>([])
  let active = $state(0)
  let status = $state<'busy' | 'failed'>()
  /** Enter came before the hits: the first is opened when they do. */
  let eager = false

  // Asks again for each text, and forgets the answer to an older one.
  $effect(() => {
    if (!open) { text = ''; hits = []; return }
    const what = text.trim()
    let current = true
    status = 'busy'
    eager = false
    const timer = setTimeout(async () => {
      try {
        const found = await search(what)
        if (current) { hits = found; active = 0; status = undefined; if (eager) void tick().then(follow) }
      } catch {
        if (current) { hits = []; status = 'failed' }
      }
    }, what ? wait : 0)
    return () => { current = false; clearTimeout(timer) }
  })

  // As a click, so that a link is followed like any other.
  const follow = () => document.getElementById(`${id}-${active}`)?.click()

  function pick(hit: H) {
    open = false
    hit.run?.()
  }
  function onkeydown(event: KeyboardEvent) {
    if (event.isComposing) return
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      if (!hits.length) return
      active = (active + (event.key === 'ArrowDown' ? 1 : -1) + hits.length) % hits.length
      document.getElementById(`${id}-${active}`)?.scrollIntoView({ block: 'nearest' })
    } else if (event.key === 'Enter') {
      event.preventDefault()
      if (status === 'busy') eager = true
      else follow()
    }
  }
</script>

{#if open}
  <dialog class="ui-dialog ui-palette" aria-label={label ?? language.t.search} {@attach modal}
    onclose={() => { open = false }} onpointerdown={(event) => { if (event.target === event.currentTarget) open = false }}>
    <div class="ui-dialog-in">
      <div class="ui-control">
        <span class="ui-control-start"><Icon name={status === 'busy' ? 'spinner' : 'search'} /></span>
        <!-- svelte-ignore a11y_autofocus (it was opened to type in) -->
        <input class="ui-input" autofocus bind:value={text} type="text" inputmode="search" autocomplete="off" spellcheck="false" placeholder="{label ?? language.t.search}…"
          role="combobox" aria-label={label ?? language.t.search} aria-expanded={hits.length > 0} aria-controls="{id}-list" aria-autocomplete="list" aria-activedescendant={hits.length ? `${id}-${active}` : undefined} {onkeydown} />
      </div>
      <div class="ui-palette-list">
        <div id="{id}-list" role="listbox" aria-label={language.t.results}>
          {#each hits as hit, i (i)}
            {#if hit.group && hit.group !== hits[i - 1]?.group}<div class="ui-list-head" role="presentation">{hit.group}</div>{/if}
            <svelte:element this={hit.href === undefined ? 'div' : 'a'} href={hit.href} id="{id}-{i}" role="option" tabindex="-1" aria-selected={i === active} data-active={i === active} class="ui-item"
              onclick={() => setTimeout(() => pick(hit))} onpointermove={() => { active = i }}>
              {#if picture}{@render picture(hit)}{:else if typeof hit.icon === 'string'}<Icon name={hit.icon} />{:else if hit.icon}<hit.icon class="ui-icon" aria-hidden="true" />{/if}
              <span class="ui-palette-hit"><span>{hit.label}</span>{#if hit.hint}<span class="ui-item-hint">{hit.hint}</span>{/if}</span>
            </svelte:element>
          {/each}
        </div>
        {#if !hits.length && status !== 'busy'}<p class="ui-list-note" role="status">{status === 'failed' ? language.t.searchFailed : language.t.noMatches}</p>{/if}
      </div>
    </div>
  </dialog>
{/if}
