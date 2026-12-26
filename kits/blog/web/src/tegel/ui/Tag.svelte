<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:55f6830bd31e875041e79d0b877eff51be772d29c0439e2cc8b9d02ac7507b86 -->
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
