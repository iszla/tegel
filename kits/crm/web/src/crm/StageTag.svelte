<!-- @component Where a deal is, or how it ended. -->
<script lang="ts">
  import Tag from "../tegel/ui/Tag.svelte";
  import { t } from "../workspace";
  import type { Deal, Stage } from "./api";
  import { reason } from "./words";

  let { deal, stages }: { deal: Deal; stages: Stage[] } = $props();
</script>

{#if deal.status === "won"}<Tag text={t("Won")} tone="ok" />
{:else if deal.status === "lost"}<span title={reason(deal.reason)}><Tag text={t("Lost")} tone="bad" /></span>
{:else}<Tag text={stages.find((s) => s.id === deal.stage)?.name ?? ""} />{/if}
