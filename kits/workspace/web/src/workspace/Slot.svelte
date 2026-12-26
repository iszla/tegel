<!--
@component
Other kits' parts of this page: `<Slot name="customer.main" props={{ customer }} />`.
An area fills it with slots: [{ name: "customer.main", Part: Deals }].
-->
<script lang="ts">
  import { slotParts } from "./current.svelte";

  let { name, props }: { name: string; props: Record<string, unknown> } = $props();
</script>

{#each slotParts(name) as { Part }, i (i)}<Part {...props} />{/each}
