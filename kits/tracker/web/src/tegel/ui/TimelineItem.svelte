<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:2a6002bed5cefd326c850b677071e1aab2d796d4ff47dafc72f272bff904eb53 -->
<!--
@component
One thing in a `Timeline`: who did what as its title, when, and what was
written about it. `small` is for what matters less, such as a changed value.
-->
<script lang="ts">
  import type { Component, Snippet } from 'svelte'
  import Icon, { type IconName } from './Icon.svelte'

  let { title, time, at, icon, before, after, small = false, children }: {
    title: string | Snippet
    /** When, as it is shown. */
    time?: string
    /** When, for the browser, and in full where the mouse rests. */
    at?: string
    icon?: IconName | Component<any>
    /** In place of an icon, such as an `Avatar`. */
    before?: Snippet
    /** Such as a `Menu`. */
    after?: Snippet
    small?: boolean
    children?: Snippet
  } = $props()

  const Own = $derived(typeof icon === 'string' ? undefined : icon)
  const full = $derived(at ? new Date(at).toLocaleString(document.documentElement.lang || undefined, { dateStyle: 'long', timeStyle: 'short' }) : undefined)
</script>

<li class={['ui-timeline-item', small && 'ui-timeline-small']}>
  {#if before}<span class="ui-timeline-mark">{@render before()}</span>
  {:else}<span class="ui-timeline-mark ui-timeline-icon" aria-hidden="true">{#if typeof icon === 'string'}<Icon name={icon} />{:else if Own}<Own class="ui-icon" />{/if}</span>{/if}
  <div class="ui-timeline-in">
    <div class="ui-timeline-head">
      <span>{#if typeof title === 'string'}{title}{:else}{@render title()}{/if}</span>
      {#if time}<time datetime={at} title={full}>{time}</time>{/if}
    </div>
    {@render children?.()}
  </div>
  {#if after}<div class="ui-timeline-after">{@render after()}</div>{/if}
</li>
