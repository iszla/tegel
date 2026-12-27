<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:93a7024323df1ae715a27a6b30070c4cc286c3c7bee393223fac16c2bda894bf -->
<!--
@component
The frame around every page: the service's name, its pages at the side or, with
`nav="top"`, across the top. The bar at the top has room for a `search` and for
`tools`, such as the user's menu. On a phone the pages are behind a button, which shows the counts of what went wrong, and `dock` can have the most used ones at the bottom. `path` is the current address.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from './Button.svelte'
  import Icon from './Icon.svelte'
  import { modal } from './modal'
  import { currentItem, type NavGroup, type NavItem } from './nav'
  import Nav from './Nav.svelte'
  import { language } from './words.svelte'

  let { brand, home = '/', groups, path, nav = 'side', switcher, more, dock, search, tools, version, children }: {
    brand: Snippet
    home?: string
    groups: NavGroup[]
    path: string
    nav?: 'side' | 'top'
    /** Beside the name, such as a `Menu` with the reader's other companies. */
    switcher?: Snippet
    /** Below the pages at the side, for links that aren't pages of their own. */
    more?: Snippet
    /** Up to five. They should be among the `groups` too. */
    dock?: NavItem[]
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

  const docked = $derived(currentItem([...groups, { items: dock ?? [] }], path)?.href)

  // The menu belongs to the page it was opened on.
  $effect(() => { void path; drawer = false })
</script>

{#snippet below()}{#if version}<footer class="ui-shell-foot">{language.t.version(version.replace(/^v(?=\d)/, ''))}</footer>{/if}{/snippet}
{#snippet name()}{#if switcher}<div class="ui-shell-name"><a class="ui-shell-brand" href={home}>{@render brand()}</a>{@render switcher()}</div>{:else}<a class="ui-shell-brand" href={home}>{@render brand()}</a>{/if}{/snippet}

<button type="button" class="ui-button ui-skip" onclick={() => { main.focus(); main.scrollIntoView() }}>{language.t.skip}</button>
<div class={['ui-shell', nav === 'side' && 'ui-shell-with-side', dock?.length && 'ui-shell-docked']}>
  {#if nav === 'side'}<div class="ui-shell-side"><Nav {groups} {path} head={name} />{@render more?.()}{@render below()}</div>{/if}
  <header class="ui-shell-bar">
    <span class="ui-shell-menu"><Button variant="ghost" square aria-label={[language.t.menu, ...wrong.map(({ label, count, about }) => about ?? `${label} ${count}`)].join(', ')} aria-haspopup="dialog" aria-expanded={drawer} onclick={() => { drawer = true }}><Icon name="menu" />{#if wrong.length}<span class="ui-count ui-tone-bad">{language.number(wrong.reduce((sum, { count = 0 }) => sum + count, 0))}</span>{/if}</Button></span>
    {@render name()}
    {#if nav === 'top'}<Nav {groups} {path} across />{/if}
    {#if search}<div class="ui-shell-search">{@render search()}</div>{/if}
    {#if tools}<div class="ui-shell-tools">{@render tools()}</div>{/if}
  </header>
  <main bind:this={main} tabindex="-1" class="ui-shell-main">{@render children()}</main>
  {#if dock?.length}
    <nav class="ui-dock" aria-label={language.t.dock}>
      {#each dock as item (item.href)}
        <a href={item.href} aria-current={item.href === docked ? 'page' : undefined}>
          {#if typeof item.icon === 'string'}<Icon name={item.icon} />{:else if item.icon}<item.icon class="ui-icon" aria-hidden="true" />{/if}
          <span>{item.label}</span>
          {#if item.count}<span class={['ui-count', item.tone && `ui-tone-${item.tone}`]}>{language.number(item.count)}</span>{/if}
        </a>
      {/each}
    </nav>
  {/if}
</div>

{#if drawer}
  <!-- A press outside closes; Escape is its key. -->
  <dialog class="ui-drawer" aria-label={language.t.menu} tabindex="-1" {@attach modal}
    onclose={() => { drawer = false }}
    onpointerdown={(event) => { if (event.clientX > event.currentTarget.getBoundingClientRect().right) drawer = false }}>
    <div class="ui-drawer-head">{@render name()}<Button variant="ghost" square aria-label={language.t.close} onclick={() => { drawer = false }}><Icon name="x" /></Button></div>
    <Nav {groups} {path} onpick={() => { drawer = false }} />
    {#if more}<div role="presentation" onclick={(event) => { if ((event.target as Element).closest('a')) drawer = false }}>{@render more()}</div>{/if}
    {@render below()}
  </dialog>
{/if}
