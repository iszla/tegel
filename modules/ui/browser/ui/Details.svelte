<!-- @component What most readers don't need to see, behind a line that says what it is. Fields in it are still sent with their form. -->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon from './Icon.svelte'

  let { label, open = $bindable(false), children }: { label: string; open?: boolean; children: Snippet } = $props()
</script>

<details class="ui-details" bind:open>
  <summary><Icon name="right" />{label}</summary>
  <div class="ui-stack">{@render children()}</div>
</details>
