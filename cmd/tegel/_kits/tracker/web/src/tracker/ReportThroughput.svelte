<!-- @component How many tasks are finished each week. -->
<script lang="ts">
  import ColumnChart from "../tegel/ui/ColumnChart.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Stat from "../tegel/ui/Stat.svelte";
  import { format, msg, t } from "../workspace";
  import { api, type Filter } from "./api";
  import { quantile } from "./csv";
  import { addDays, monday } from "./days";
  import Report from "./Report.svelte";
  import { points, tasks } from "./words";

  let { filter, from, to }: { filter: Filter; from: string; to: string } = $props();

  const load = new Load(() => api.reportCompletions({ filter, from, to }));
  const list = $derived(load.data ?? []);
  const weeks = $derived.by(() => {
    const all: { week: string; count: number; points: number }[] = [];
    for (let week = monday(from); week <= to; week = addDays(week, 7)) {
      const done = list.filter((c) => monday(c.done.slice(0, 10)) === week);
      all.push({ week, count: done.length, points: done.reduce((n, c) => n + c.estimate, 0) });
    }
    return all;
  });
</script>

<div class="ui-stats">
  <Stat label={t(msg("Finished", "several tasks"))} value={tasks(list.length)} sub={points(list.reduce((n, c) => n + c.estimate, 0))} />
  <Stat label={t("In a usual week")} value={tasks(quantile(weeks.map((w) => w.count), 0.5))} sub={points(quantile(weeks.map((w) => w.points), 0.5))} />
</div>
<Report
  title={t("Throughput")}
  read={t("Tasks finished for the first time each week. Even bars make it possible to tell when something will be done; high ones usually mean that many were closed at once.")}
  file="throughput-{from}-{to}"
  head={[t("Week from"), t("Tasks"), t("Points")]}
  rows={weeks.map((w) => [w.week, w.count, w.points])}
  error={load.error}
>
  <ColumnChart label={t("Throughput per week")} series={[t("Tasks")]} data={weeks.map((w) => ({ name: format.shortDate(w.week), values: [w.count] }))} />
</Report>
