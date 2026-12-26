<!-- @component How much there is in each kind of status day by day, or with `burnup` only what is done and what is left. -->
<script lang="ts">
  import ColumnChart from "../tegel/ui/ColumnChart.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Stat from "../tegel/ui/Stat.svelte";
  import { format, msg, t } from "../workspace";
  import { api, type Category, type Filter } from "./api";
  import Report from "./Report.svelte";
  import { num, points, range, tasks } from "./words";

  let { burnup, filter, from, to }: { burnup: boolean; filter: Filter; from: string; to: string } = $props();

  const load = new Load(() => api.reportFlow({ filter, from, to }));
  const list = $derived(load.data ?? []);
  type Day = (typeof list)[number];
  const inPoints = $derived(list.some((d) => Object.values(d.points ?? {}).some((n) => n > 0)));
  const unit = $derived(inPoints ? points : tasks);
  const amount = (d: Day | undefined, ...of: Category[]) => of.reduce((n, c) => n + ((inPoints ? d?.points : d?.count)?.[c] ?? 0), 0);
  const wip = (d?: Day) => amount(d, "in_progress", "blocked");
  const total = (d?: Day) => amount(d, "done", "blocked", "in_progress", "todo");

  const done = $derived(t(msg("Done", "an amount of work")));
  const bands = $derived<{ name: string; of: Category[] }[]>(
    burnup
      ? [{ name: done, of: ["done"] }, { name: t("Left"), of: ["blocked", "in_progress", "todo"] }]
      : [{ name: done, of: ["done"] }, { name: t("Blocked"), of: ["blocked"] }, { name: t("In progress"), of: ["in_progress"] }, { name: t("To do"), of: ["todo"] }],
  );
  // A long range has a column a week, for the last day of each.
  const shown = $derived(list.length > 45 ? list.filter((_, i) => (list.length - 1 - i) % 7 === 0) : list);
  const first = $derived(list[0]);
  const last = $derived(list.at(-1));
  const added = $derived(total(last) - total(first));
</script>

<div class="ui-stats">
  {#if burnup}
    <Stat label={done} value={unit(amount(last, "done"))} sub={t("of {all} in all", { all: num(total(last)) })} />
    <Stat label={t("Scope added")} value={`${added > 0 ? "+" : ""}${unit(added)}`} sub={t("since {since}", { since: format.shortDate(from) })} />
  {:else}
    <Stat label={t("Done in the range")} value={unit(amount(last, "done") - amount(first, "done"))} sub={range(from, to)} />
    <Stat label={t("Work in progress, now")} value={unit(wip(last))} sub={t("{peak} at most", { peak: num(Math.max(0, ...list.map(wip))) })} />
    <Stat label={t("Blocked, now")} value={unit(amount(last, "blocked"))} sub={t("in a blocked status")} />
  {/if}
</div>
<Report
  title={burnup ? t("Burn-up") : t("Cumulative flow")}
  read={burnup
    ? t("What is done, with what is left on top of it. When the whole grows, work was added. Tasks that moved count where they are today.")
    : t("How much is in each kind of status over time. An “In progress” band that widens means that work is piling up; a flat “Done” band means that nothing is finished.")}
  file={`${burnup ? "burnup" : "cumulative-flow"}-${from}-${to}`}
  head={[t("Day"), ...bands.map((b) => b.name)]}
  rows={list.map((d) => [d.day, ...bands.map((b) => amount(d, ...b.of))])}
  error={load.error}
>
  <ColumnChart label={burnup ? t("Burn-up") : t("Cumulative flow")} series={bands.map((b) => b.name)} data={shown.map((d) => ({ name: format.shortDate(d.day), values: bands.map((b) => amount(d, ...b.of)) }))} format={num} height="16rem" />
</Report>
