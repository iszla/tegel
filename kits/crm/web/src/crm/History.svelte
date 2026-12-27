<!-- @component What was written and what happened about a customer, or one of their deals, the latest first. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import Timeline from "../tegel/ui/Timeline.svelte";
  import { msg, onLive, People, t, workspace } from "../workspace";
  import { api, TOPIC, type Entry } from "./api";
  import HistoryItem from "./HistoryItem.svelte";
  import Write from "./Write.svelte";

  let { customer, deal }: { customer: string; deal?: string } = $props();

  const people = new People();
  let written = $state(false);
  let limit = $state(20);
  const about = $derived(deal ? { deal } : { customer });
  const load = new Load(() => api.entries({ ...about, written, limit }));
  onLive(TOPIC, () => void load.reload());

  // One page grows for as long as the API allows, since all of it is fetched again
  // when something happens. What is older comes page by page, from where that ends.
  const end = $derived(load.data?.next ?? "");
  let older = $derived.by(() => ({ from: end, entries: [] as Entry[] }));
  const more = new Action();
  const showMore = () =>
    more.run(async () => {
      if (limit < 100) {
        limit = Math.min(limit + 40, 100);
        return;
      }
      const page = await api.entries({ ...about, written, after: older.from, limit: 100 });
      older = { from: page.next, entries: [...older.entries, ...page.entries] };
    });
</script>

{#if workspace.can("crm.edit")}<Write {customer} {deal} onsaved={load.reload} />{/if}
<Choice label={t("Which")} value={written ? "written" : ""} options={[{ value: "", label: t(msg("Everything", "the whole timeline")) }, { value: "written", label: t("Written and sent") }]} onchange={(v) => { written = v === "written"; }} />
<Failure text={load.error} />
{#if load.data?.entries.length}
  <Timeline label={t("Timeline")}>
    {#each [...load.data.entries, ...older.entries] as entry (entry.id)}<HistoryItem {entry} who={people.name(entry.author)} deals={!deal} changed={() => void load.reload()} />{/each}
  </Timeline>
{/if}
<Failure text={more.error} />
{#if older.from}<div><Button busy={more.busy} onclick={() => void showMore()}>{t("Show more")}</Button></div>{/if}
