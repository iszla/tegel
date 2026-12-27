<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:498ac80de8ba12ad5df317cac791022c9f12a67eed25817c9edef39fe5094cc8 -->
<!-- @component Rows of things that aren't alike enough for a table: `ListItem`s. `label` says what they are, for who can't see the heading above. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { label, children }: { label: string; children: Snippet } = $props()
</script>

<ul class="ui-list" aria-label={label}>{@render children()}</ul>
