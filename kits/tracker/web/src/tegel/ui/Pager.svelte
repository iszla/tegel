<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:bb01083dd678a5bc80143429abbae86367f25f824a0017ca29d9a791705dd54b -->
<!-- @component Goes through a long list a page at a time. `skip` is how many come before this page. Nothing when all fit on one. -->
<script lang="ts">
  import Button from './Button.svelte'
  import Icon from './Icon.svelte'
  import { language } from './words.svelte'

  let { total, size, skip = $bindable(0) }: { total: number; size: number; skip?: number } = $props()

  const n = language.number
</script>

{#if total > size}
  <div class="ui-pager">
    <span class="ui-num" role="status">{language.t.range(n(Math.min(skip + 1, total)), n(Math.min(total, skip + size)), n(total))}</span>
    <div class="ui-row">
      <!-- They stay in reach of the keyboard at both ends. -->
      <Button small aria-disabled={skip <= 0} onclick={() => { skip = Math.max(0, skip - size) }}><Icon name="left" />{language.t.previous}</Button>
      <Button small aria-disabled={skip + size >= total} onclick={() => { if (skip + size < total) skip += size }}>{language.t.next}<Icon name="right" /></Button>
    </div>
  </div>
{/if}
