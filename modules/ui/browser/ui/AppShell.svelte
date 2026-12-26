<!--
@component
The frame around every page: the service's name, its pages at the side or, with
`nav="top"`, across the top. The bar at the top has room for a `search` and for
`tools`, such as the user's menu. On a phone the pages are behind a button, which shows the counts of what went wrong. `path` is the current address.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from './Button.svelte'
  import Icon from './Icon.svelte'
  import { modal } from './modal'
  import type { NavGroup } from './nav'
  import Nav from './Nav.svelte'
  import { language } from './words.svelte'

  let { brand, home = '/', groups, path, nav = 'side', search, tools, version, children }: {
    brand: Snippet
    home?: string
    groups: NavGroup[]
    path: string
    nav?: 'side' | 'top'
    /** Such as a `SearchInput`. */
    search?: Snippet
    tools?: Snippet
    /** The version of the service: at the bottom of the side, and of the menu on a phone. */
    version?: string
    children: Snippet
  } = $props()

  let drawer = $state(false)
  let main: HTMLElement
  const wrong = $derived(groups.flatMap(({ items }) => items).filter(({ count, tone }) => count && tone === 'bad'))

  // The menu belongs to the page it was opened on.
  $effect(() => { void path; drawer = false })
</script>

{#snippet below()}{#if version}<footer class="ui-shell-foot">{language.t.version(version.replace(/^v(?=\d)/, ''))}</footer>{/if}{/snippet}
{#snippet name()}<a class="ui-shell-brand" href={home}>{@render brand()}</a>{/snippet}

<button type="button" class="ui-button ui-skip" onclick={() => { main.focus(); main.scrollIntoView() }}>{language.t.skip}</button>
<div class={['ui-shell', nav === 'side' && 'ui-shell-with-side']}>
  {#if nav === 'side'}<div class="ui-shell-side"><Nav {groups} {path} head={name} />{@render below()}</div>{/if}
  <header class="ui-shell-bar">
    <span class="ui-shell-menu"><Button variant="ghost" square aria-label={[language.t.menu, ...wrong.map(({ label, count, about }) => about ?? `${label} ${count}`)].join(', ')} aria-haspopup="dialog" aria-expanded={drawer} onclick={() => { drawer = true }}><Icon name="menu" />{#if wrong.length}<span class="ui-count ui-tone-bad">{language.number(wrong.reduce((sum, { count = 0 }) => sum + count, 0))}</span>{/if}</Button></span>
    {@render name()}
    {#if nav === 'top'}<Nav {groups} {path} across />{/if}
    {#if search}<div class="ui-shell-search">{@render search()}</div>{/if}
    {#if tools}<div class="ui-shell-tools">{@render tools()}</div>{/if}
  </header>
  <main bind:this={main} tabindex="-1" class="ui-shell-main">{@render children()}</main>
</div>

{#if drawer}
  <!-- A press outside closes; Escape is its key. -->
  <dialog class="ui-drawer" aria-label={language.t.menu} tabindex="-1" {@attach modal}
    onclose={() => { drawer = false }}
    onpointerdown={(event) => { if (event.clientX > event.currentTarget.getBoundingClientRect().right) drawer = false }}>
    <div class="ui-drawer-head">{@render name()}<Button variant="ghost" square aria-label={language.t.close} onclick={() => { drawer = false }}><Icon name="x" /></Button></div>
    <Nav {groups} {path} onpick={() => { drawer = false }} />
    {@render below()}
  </dialog>
{/if}
