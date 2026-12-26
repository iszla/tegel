<!-- @component A word about something: its state or its kind. A `dot` makes a state easier to find in a list; `onremove` is for a filter that can go. -->
<script lang="ts">
  import Icon from './Icon.svelte'
  import { language } from './words.svelte'

  let { text, tone = 'plain', dot = false, href, onremove }: {
    text: string
    tone?: 'plain' | 'accent' | 'info' | 'ok' | 'warn' | 'bad'
    dot?: boolean
    href?: string
    onremove?: () => void
  } = $props()
</script>

<svelte:element this={href === undefined ? 'span' : 'a'} {href} class="ui-tag ui-tone-{tone}">
  {#if dot}<span class="ui-tag-dot"></span>{/if}
  <span class="ui-tag-text">{text}</span>
  {#if onremove}<button type="button" aria-label={language.t.remove(text)} onclick={onremove}><Icon name="x" /></button>{/if}
</svelte:element>
