<!-- @component What happened, one after the other: `TimelineItem`s. `label` says what it is about, for who can't see the heading above. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { label, children }: { label: string; children: Snippet } = $props()
</script>

<ol class="ui-timeline" aria-label={label}>{@render children()}</ol>
