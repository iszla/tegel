<!-- @component Looks like a search field, and opens a `SearchPalette`. For the bar at the top. `keys` is its shortcut. -->
<script lang="ts">
  import type { HTMLButtonAttributes } from 'svelte/elements'
  import Icon from './Icon.svelte'
  import { language } from './words.svelte'

  let { label, keys = 'Ctrl K', class: extra, ...rest }: { label?: string; keys?: string } & HTMLButtonAttributes = $props()
</script>

<button type="button" class={['ui-input ui-search-button', extra]} aria-haspopup="dialog" {...rest}>
  <Icon name="search" /><span>{label ?? language.t.search}</span>{#if keys}<kbd class="ui-kbd" aria-hidden="true">{keys}</kbd>{/if}
</button>
