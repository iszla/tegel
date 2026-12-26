<!-- @component What was planned for each period, and what came of it. -->
<script lang="ts">
  import ColumnChart from "../tegel/ui/ColumnChart.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Stat from "../tegel/ui/Stat.svelte";
  import { format, msg, t } from "../workspace";
  import { api, type Filter } from "./api";
  import Report from "./Report.svelte";
  import { num, points, tasks } from "./words";

  let { filter }: { filter: Filter } = $props();

  const load = new Load(() => api.reportPlanned({ filter }));
  const list = $derived(load.data ?? []);
  const inPoints = $derived(list.some((r) => r.plannedPoints > 0));
  const unit = $derived(inPoints ? points : tasks);
  const of = (r: (typeof list)[number]) => (inPoints ? { planned: r.plannedPoints, done: r.plannedDonePoints, added: r.addedPoints, addedDone: r.addedDonePoints } : { planned: r.planned, done: r.plannedDone, added: r.added, addedDone: r.addedDone });
  const last = $derived(list.at(-1));
  const share = $derived(last ? of(last).done / Math.max(1, of(last).planned) : 0);
</script>

<div class="ui-stats">
  <Stat label={t("Planned work delivered")} value={last ? format.percent(Math.round(share * 100) / 100) : "–"} sub={last?.name ?? t("no period recorded yet")} />
  <Stat label={t("Added after the start")} value={last ? unit(of(last).added) : "–"} sub={last && t("{n} of them done", { n: last.addedDone })} />
</div>
<Report
  title={t("Planned and delivered")}
  read={t("What was planned when each period started, how much of it was done when it ended, and what was added later and got done. A period under way shows how it stands now.")}
  file="planned-vs-delivered"
  head={[t("Period"), t("Planned"), t("Planned, done"), t("Planned points"), t("Planned points, done"), t(msg("Added", "after the start")), t("Added, done"), t("Taken out")]}
  rows={list.map((r) => [r.name, r.planned, r.plannedDone, r.plannedPoints, r.plannedDonePoints, r.added, r.addedDone, r.dropped])}
  error={load.error}
>
  {#if load.data && !list.length}<p class="ui-muted">{t("No period has started with a plan yet. The plan is recorded on a period's first day.")}</p>
  {:else}
    <ColumnChart
      label={t("Planned against delivered per period")}
      series={[t("Planned, done"), t("Added, done"), t("Planned, not done")]}
      data={list.map((r) => ({ name: r.name, values: [of(r).done, of(r).addedDone, Math.max(0, of(r).planned - of(r).done)] }))}
      format={num}
      height="16rem"
    />
  {/if}
</Report>
