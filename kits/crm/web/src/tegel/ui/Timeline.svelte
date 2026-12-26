<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:392e17a73f37b709e6aa8e7bce4c561c1454319e99e1e89b0058ac6a08b26db3 -->
<!-- @component What happened, one after the other: `TimelineItem`s. `label` says what it is about, for who can't see the heading above. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { label, children }: { label: string; children: Snippet } = $props()
</script>

<ol class="ui-timeline" aria-label={label}>{@render children()}</ol>
