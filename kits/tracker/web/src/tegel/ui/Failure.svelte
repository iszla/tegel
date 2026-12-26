<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:d7de35e9f0ec9ec11e115d99602fd7074d092131d562c0cf45171a1f5fd4c123 -->
<!-- @component Why something didn't work, and nothing while there is no `text`. With `onretry` it can be tried again. -->
<script lang="ts">
  import Button from './Button.svelte'
  import Notice from './Notice.svelte'
  import { language } from './words.svelte'

  let { text, onretry }: { text?: string; onretry?: () => void } = $props()
</script>

{#if text}
  <Notice tone="bad" role="alert">
    {text}
    {#if onretry}<div style:margin-top="0.5rem"><Button small onclick={onretry}>{language.t.retry}</Button></div>{/if}
  </Notice>
{/if}
