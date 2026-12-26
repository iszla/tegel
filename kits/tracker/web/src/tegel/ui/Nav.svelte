<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:38770d5aaac3b3bc8148c8dbf12eb6f7e706ab1850fe84c10da983ff451ac835 -->
<!-- @component The links of `AppShell`. -->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon from './Icon.svelte'
  import { currentItem, type NavGroup } from './nav'
  import { language } from './words.svelte'

  let { groups, path, across = false, onpick, head }: { groups: NavGroup[]; path: string; across?: boolean; onpick?: () => void; head?: Snippet } = $props()

  const id = $props.id()
  const current = $derived(currentItem(groups, path))
</script>

<nav aria-label={language.t.navigation} class={['ui-nav', across && 'ui-nav-across']}>
  {@render head?.()}
  {#each groups as group, i (i)}
    <div class="ui-nav-group" role={group.label ? 'group' : undefined} aria-labelledby={group.label ? `${id}-${i}` : undefined}>
      {#if group.label}<div class="ui-nav-head" id="{id}-{i}">{group.label}</div>{/if}
      {#each group.items as item (item.href)}
        <a href={item.href} aria-current={item === current ? 'page' : undefined} onclick={onpick}>
          {#if typeof item.icon === 'string'}<Icon name={item.icon} />{:else if item.icon}<item.icon class="ui-icon" aria-hidden="true" />{/if}
          {item.label}
          {#if item.count}<span class={['ui-count', item.tone && `ui-tone-${item.tone}`]} title={item.about} aria-hidden={item.about ? 'true' : undefined}>{language.number(item.count)}</span>{#if item.about}<span class="ui-hidden">{item.about}</span>{/if}{/if}
        </a>
      {/each}
    </div>
  {/each}
</nav>
