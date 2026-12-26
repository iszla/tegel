<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:0e9461ba59ec921a0bb396066c5178af9129ee9e375c79bf1994dccda9c4e039 -->
<!-- @component How much is done, from 0 to 1, or that something goes on when `value` is undefined. -->
<script lang="ts">
  import { language } from './words.svelte'

  let { label, value, tone = 'accent', text, bare = false }: {
    label: string
    value?: number
    tone?: 'accent' | 'info' | 'ok' | 'warn' | 'bad'
    /** Instead of the percentage: "12 of 30". */
    text?: string
    /** Only the bar. */
    bare?: boolean
  } = $props()

  const done = $derived(value === undefined ? undefined : Math.min(1, Math.max(0, value)))
  // Not 100 % before it is.
  const shown = $derived(text ?? (done === undefined ? '' : language.number(Math.floor(done * 100) / 100, { style: 'percent' })))
</script>

<div class="ui-progress ui-tone-{tone}">
  {#if !bare}<div class="ui-progress-head"><span>{label}</span><span class="ui-muted ui-num">{shown}</span></div>{/if}
  <progress aria-label={label} value={done} max={1} aria-valuetext={shown || undefined}></progress>
</div>
