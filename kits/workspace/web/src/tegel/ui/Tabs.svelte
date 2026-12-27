<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:0b6a73d45648c2f5fb79b9fd756bb05b74f53b35463e6b4c3114e1b32bc54c64 -->
<!--
@component
Views of the same thing. With `href`s they are pages, and `value` is the
current one's; otherwise the content is the chosen tab's.
-->
<script lang="ts" generics="T extends string">
  import type { Snippet } from 'svelte'

  let { label, items, value = $bindable(), children }: {
    label: string
    items: { value: T; label: string; count?: number; href?: string }[]
    value?: T
    children?: Snippet<[T]>
  } = $props()

  const id = $props.id()
  const chosen = $derived(items.find((item) => item.value === value)?.value ?? items[0]?.value)
  const links = $derived(items.some((item) => item.href !== undefined))
  let list = $state<HTMLElement>()

  // In the middle, where there isn't room for all of them.
  $effect(() => {
    void chosen
    const current = list?.querySelector('[aria-current="page"], [aria-selected="true"]')
    if (!list || !current) return
    const [row, tab] = [list.getBoundingClientRect(), current.getBoundingClientRect()]
    list.scrollLeft += tab.left - row.left - (row.width - tab.width) / 2
  })

  function onkeydown(event: KeyboardEvent) {
    const at = items.findIndex((item) => item.value === chosen)
    const to = event.key === 'ArrowRight' ? (at + 1) % items.length : event.key === 'ArrowLeft' ? (at || items.length) - 1 : event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1 : -1
    if (to < 0) return
    event.preventDefault()
    value = items[to].value
    list?.querySelectorAll('button')[to].focus()
  }
</script>

{#snippet text(item: (typeof items)[number])}{item.label}{#if item.count !== undefined}<span class="ui-count">{item.count}</span>{/if}{/snippet}

{#if links}
  <nav bind:this={list} class="ui-tabs" aria-label={label}>
    {#each items as item (item.value)}<a class="ui-tab" href={item.href} aria-current={item.value === chosen ? 'page' : undefined}>{@render text(item)}</a>{/each}
  </nav>
  {@render children?.(chosen)}
{:else}
  <div bind:this={list} class="ui-tabs" role="tablist" tabindex="-1" aria-label={label} {onkeydown}>
    {#each items as item (item.value)}
      <button type="button" role="tab" id="{id}-{item.value}" class="ui-tab" aria-selected={item.value === chosen} aria-controls={item.value === chosen ? id : undefined} tabindex={item.value === chosen ? 0 : -1} onclick={() => { value = item.value }}>{@render text(item)}</button>
    {/each}
  </div>
  <div {id} role="tabpanel" aria-labelledby="{id}-{chosen}">{@render children?.(chosen)}</div>
{/if}
