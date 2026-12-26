<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:559f62f34dea36fb07c240a787827556789e1b72c67f47438481634efa875639 -->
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
