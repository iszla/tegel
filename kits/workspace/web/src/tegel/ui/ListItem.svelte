<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:d3d5ef10f03afa3a9ee3f235d35e84c7c8aec7ac2ddee6b27231dbfe19b00954 -->
<!--
@component
A row in a `List`: its name, and under it what else there is to say. With
`href` or `onclick` all of the row leads there, except what is in `after`,
such as buttons and tags. `before` is for more than an icon, and `children`
are lines of their own below.
-->
<script lang="ts">
  import type { Component, Snippet } from 'svelte'
  import Icon, { type IconName } from './Icon.svelte'

  let { title, sub, href, onclick, icon, before, after, dim = false, children }: {
    title: string | Snippet
    /** Several are beside each other, and those that are empty are left out. */
    sub?: string | (string | false | undefined)[] | Snippet
    href?: string
    onclick?: () => void
    icon?: IconName | Component<any>
    before?: Snippet
    after?: Snippet
    /** Done, or turned off. */
    dim?: boolean
    children?: Snippet
  } = $props()

  const Own = $derived(typeof icon === 'string' ? undefined : icon)
  const subs = $derived(typeof sub === 'function' ? [] : [sub].flat().filter(Boolean))
</script>

{#snippet name()}{#if typeof title === 'string'}{title}{:else}{@render title()}{/if}{/snippet}

<li class={['ui-list-row', dim && 'ui-list-dim']}>
  {#if before}{@render before()}{:else if typeof icon === 'string'}<Icon name={icon} />{:else if Own}<Own class="ui-icon" aria-hidden="true" />{/if}
  <div class="ui-list-text">
    {#if href !== undefined}<a class="ui-list-name" {href} {onclick}>{@render name()}</a>
    {:else if onclick}<button type="button" class="ui-list-name" {onclick}>{@render name()}</button>
    {:else}<span class="ui-list-name">{@render name()}</span>{/if}
    {#if typeof sub === 'function'}<div class="ui-list-sub">{@render sub()}</div>
    {:else if subs.length}<div class="ui-list-sub">{#each subs as text, i (i)}<span>{text}</span>{/each}</div>{/if}
    {@render children?.()}
  </div>
  {#if after}<div class="ui-list-after">{@render after()}</div>{/if}
</li>
