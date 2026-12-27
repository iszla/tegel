<!-- @component All deals in a table, a page at a time. -->
<script lang="ts">
  import Avatar from "../tegel/ui/Avatar.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import DataTable, { type Column } from "../tegel/ui/DataTable.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Pager from "../tegel/ui/Pager.svelte";
  import { format, msg, onLive, People, query, setQuery, t } from "../workspace";
  import { api, PAGE, TOPIC, type Deal, type DealFilter } from "./api";
  import { dealLink } from "./open";
  import StageTag from "./StageTag.svelte";

  let { owner }: { owner: string } = $props();

  const people = new People();
  const setup = new Load(api.setup);
  const status = $derived(query().get("status") ?? "open");
  const offset = $derived(Number(query().get("from")) || 0);
  const page = new Load(() => api.deals({ owner, status: status === "all" ? undefined : (status as DealFilter["status"]) }, offset));
  onLive(TOPIC, () => void page.reload());

  const columns = $derived<Column<Deal>[]>([
    { key: "name", label: t("Deal"), unsortable: true },
    { key: "customerName", label: t("Customer"), unsortable: true },
    { key: "stage", label: t("Stage"), cell: stage, unsortable: true },
    { key: "value", label: t("Value"), text: (d) => format.money(d.value, d.currency), end: true, unsortable: true },
    { key: "closes", label: t("Expected close"), text: (d) => (d.closes ? format.shortDate(d.closes) : ""), end: true, unsortable: true },
    { key: "owner", label: t("Responsible"), cell: responsible, unsortable: true },
  ]);
</script>

{#snippet stage(d: Deal)}<StageTag deal={d} stages={setup.data?.stages ?? []} />{/snippet}
{#snippet responsible(d: Deal)}<span class="ui-row"><Avatar id={d.owner} name={people.name(d.owner)} />{people.name(d.owner)}</span>{/snippet}

<Choice
  label={t("Which")}
  value={status}
  options={[
    { value: "open", label: t(msg("Open", "several deals")) },
    { value: "won", label: t(msg("Won", "several deals")) },
    { value: "lost", label: t(msg("Lost", "several deals")) },
    { value: "all", label: t("All") },
  ]}
  onchange={(v) => setQuery({ status: v === "open" ? "" : v, from: "" })}
/>
<Failure text={page.error} />
{#if page.data?.total === 0}<Empty title={t("No deals here")} />
{:else if page.data}
  <DataTable label={t("Deals")} rows={page.data.deals} {columns} key={(d) => d.id} name={(d) => d.name} href={(d) => dealLink(d.id)} />
  <Pager total={page.data.total} size={PAGE} bind:skip={() => offset, (skip) => setQuery({ from: skip ? String(skip) : "" })} />
{/if}
