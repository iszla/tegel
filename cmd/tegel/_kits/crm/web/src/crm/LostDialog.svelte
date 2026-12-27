<!-- @component Asks why, then marks the deal as lost. -->
<script lang="ts">
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Radio from "../tegel/ui/Radio.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { t } from "../workspace";
  import { api } from "./api";
  import { reason } from "./words";

  let { deal, onclose, onlost }: { deal: { id: string; name: string }; onclose: () => void; onlost: () => void } = $props();

  const setup = new Load(api.setup);
  let why = $state<string>();

  async function save() {
    if (!why) throw new Error(t("Choose at least one."));
    await api.move(deal.id, { status: "lost", reason: why });
    toast.ok(t("Marked as lost"));
    onlost();
  }
</script>

<FormDialog open title={t("Why was it lost?")} action={t("Mark as lost")} onsave={save} {onclose}>
  <p class="ui-muted">{deal.name}</p>
  <Radio label={t("Why was it lost?")} bind:value={why} options={(setup.data?.reasons ?? []).map((id) => ({ value: id, label: reason(id) }))} />
</FormDialog>
