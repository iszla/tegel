<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:699d22a2052bda40431135b88db1e07d8df33f6514a6566f3d22ae1640a861c3 -->
<!-- @component Something to know about the page. With `onclose` it can be taken away. -->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from './Button.svelte'
  import Icon from './Icon.svelte'
  import { language } from './words.svelte'

  let { tone = 'info', title, role, onclose, children }: {
    tone?: 'info' | 'ok' | 'warn' | 'bad'
    title?: string
    /** "status" or "alert" for one that comes while the page is read. */
    role?: 'status' | 'alert'
    onclose?: () => void
    children?: Snippet
  } = $props()
</script>

<div class="ui-notice ui-tone-{tone}" {role}>
  <Icon name={tone} />
  <div class="ui-notice-text">
    {#if title}<div class="ui-notice-title">{title}</div>{/if}
    {@render children?.()}
  </div>
  {#if onclose}<Button small square variant="ghost" aria-label={language.t.dismiss} onclick={onclose}><Icon name="x" /></Button>{/if}
</div>
