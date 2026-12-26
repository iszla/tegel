<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:0d3349251af965ed4f63917ae19f415bf29b02bccc1e3853cf368f9c816f868d -->
<!-- @component What can be done with the selected rows, at the bottom of the window. Nothing while `count` is 0. -->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import { bar } from './bar'
  import Button from './Button.svelte'
  import Icon from './Icon.svelte'
  import { language } from './words.svelte'

  let { count, onclear, children }: { count: number; onclear: () => void; children: Snippet } = $props()
</script>

{#if count > 0}
  <div {@attach bar} class="ui-bulk" role="group" aria-label={language.t.actions}>
    <span class="ui-bulk-text" role="status">{language.t.selected(language.number(count))}</span>
    {@render children()}
    <Button variant="ghost" square aria-label={language.t.clearSelection} onclick={onclear}><Icon name="x" /></Button>
  </div>
{/if}
