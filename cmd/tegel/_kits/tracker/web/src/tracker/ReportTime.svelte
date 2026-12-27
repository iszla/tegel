<!-- @component How many days each finished task took, from its start or from when it was made. -->
<script lang="ts">
  import Choice from "../tegel/ui/Choice.svelte";
  import Details from "../tegel/ui/Details.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Stat from "../tegel/ui/Stat.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import { format, msg, t } from "../workspace";
  import { api, type Filter } from "./api";
  import { quantile } from "./csv";
  import DotChart from "./DotChart.svelte";
  import { taskLink } from "./nav";
  import Report from "./Report.svelte";
  import { days, num, range, tasks } from "./words";

  let { filter, from, to }: { filter: Filter; from: string; to: string } = $props();

  let measure = $state<"cycle" | "lead">("cycle");
  const load = new Load(() => api.reportCompletions({ filter, from, to }));
  const list = $derived(load.data ?? []);
  const took = (c: (typeof list)[number]) => (measure === "cycle" ? c.cycleDays : c.leadDays);
  const half = $derived(quantile(list.map(took), 0.5));
  const most = $derived(quantile(list.map(took), 0.85));
  const name = $derived(measure === "cycle" ? t("Cycle time") : t("Lead time"));
</script>

<div class="ui-stats">
  <Stat label={t("Half are done within")} value={days(half)} sub={measure === "cycle" ? t("from started to done") : t("from created to done")} />
  <Stat label={t("Most are done within")} value={days(most)} sub={t("85% of the tasks")} />
  <Stat label={t(msg("Finished", "several tasks"))} value={tasks(list.length)} sub={range(from, to)} />
</div>
<Report
  title={name}
  read={measure === "cycle"
    ? t("Each dot is a task, on the day it was first done. The higher up, the more days since work on it started. Dots far above the 85% line are worth a look.")
    : t("Each dot is a task, on the day it was first done. The higher up, the more days since it was created: how long somebody waited for it.")}
  file="{measure}-time-{from}-{to}"
  head={[t("Task"), t("Title"), t("Done"), t("Days from started"), t("Days from created"), t("Estimate")]}
  rows={list.map((c) => [c.key, c.title, c.done.slice(0, 10), c.cycleDays, c.leadDays, c.estimate])}
  error={load.error}
>
  <Choice label={t("Measure")} bind:value={measure} options={[{ value: "cycle", label: t("Cycle time") }, { value: "lead", label: t("Lead time") }]} />
  <DotChart label={name} {from} {to} dots={list.map((c) => ({ id: c.taskId, at: Date.parse(c.done), value: took(c), name: `${c.key} ${c.title}` }))} lines={list.length ? [{ name: format.percent(0.5), value: half }, { name: format.percent(0.85), value: most }] : []} />
  {#if list.length}
    <Details label={t("Show as a table")}>
      <Table label={name}>
        <thead><tr><th>{t("Task")}</th><th>{t("Done")}</th><th class="ui-end">{t("Days from started")}</th><th class="ui-end">{t("Days from created")}</th></tr></thead>
        <tbody>
          {#each list as c (c.taskId)}<tr><td><a class="ui-link" href={taskLink(c.key)}>{c.key} {c.title}</a></td><td>{format.shortDate(c.done)}</td><td class="ui-end">{num(c.cycleDays)}</td><td class="ui-end">{num(c.leadDays)}</td></tr>{/each}
        </tbody>
      </Table>
    </Details>
  {/if}
</Report>
