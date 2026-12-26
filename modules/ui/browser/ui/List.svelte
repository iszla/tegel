<!-- @component Rows of things that aren't alike enough for a table: `ListItem`s. `label` says what they are, for who can't see the heading above. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { label, children }: { label: string; children: Snippet } = $props()
</script>

<ul class="ui-list" aria-label={label}>{@render children()}</ul>
