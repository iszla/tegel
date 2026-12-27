<!-- @component A deal, beside the page. -->
<script lang="ts">
  import Failure from "../tegel/ui/Failure.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Panel from "../tegel/ui/Panel.svelte";
  import { link, onLive, t } from "../workspace";
  import { api, TOPIC } from "./api";
  import DealBody from "./DealBody.svelte";

  let { id, onclose }: { id: string; onclose: () => void } = $props();

  const load = new Load(() => api.deal(id));
  onLive(TOPIC, () => void load.reload());
  // Not the one before, while another is on its way.
  const deal = $derived(load.data?.id === id ? load.data : undefined);
</script>

<Panel title={deal?.name ?? t("Deal")} {onclose}>
  {#snippet head()}{#if deal}<a class="ui-link" href={link(`customers/${deal.customer}`)}>{deal.customerName}</a>{/if}{/snippet}
  <Failure text={load.error} />
  {#key deal?.id}
    {#if deal}<DealBody {deal} changed={load.reload} ondeleted={onclose} />{/if}
  {/key}
</Panel>
