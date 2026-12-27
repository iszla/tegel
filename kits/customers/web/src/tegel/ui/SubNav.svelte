<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:b8ac6b3dbc61ea6dfd9d793a3612c37b83a5b4ef12e0df934d5150d02e6b9360 -->
<!--
@component
The parts of one page, such as settings: a menu beside them, in groups with
headings. On a phone the menu is a line above. `path` is the current address,
and `children` are the part it leads to. For a few without groups, use `Tabs`.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon from './Icon.svelte'
  import { currentItem, type NavGroup } from './nav'

  let { label, groups, path, children }: { label: string; groups: NavGroup[]; path: string; children: Snippet } = $props()

  const id = $props.id()
  const current = $derived(currentItem(groups, path))
  let nav: HTMLElement

  // On a phone, where only some of the line is in view.
  $effect(() => {
    void current
    const link = nav.querySelector('[aria-current="page"]')
    if (!link) return
    const [line, at] = [nav.getBoundingClientRect(), link.getBoundingClientRect()]
    nav.scrollLeft += at.left - line.left - (line.width - at.width) / 2
  })
</script>

<div class="ui-subnav">
  <nav bind:this={nav} aria-label={label} class="ui-nav">
    {#each groups as group, i (i)}
      <div class="ui-nav-group" role={group.label ? 'group' : undefined} aria-labelledby={group.label ? `${id}-${i}` : undefined}>
        {#if group.label}<div class="ui-nav-head" id="{id}-{i}">{group.label}</div>{/if}
        {#each group.items as item (item.href)}
          <a href={item.href} aria-current={item === current ? 'page' : undefined}>
            {#if typeof item.icon === 'string'}<Icon name={item.icon} />{:else if item.icon}<item.icon class="ui-icon" aria-hidden="true" />{/if}
            {item.label}
          </a>
        {/each}
      </div>
    {/each}
  </nav>
  <div class="ui-subnav-page">{@render children()}</div>
</div>
