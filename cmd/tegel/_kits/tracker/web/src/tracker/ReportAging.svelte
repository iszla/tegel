<!-- @component Open work by how long ago it was started. -->
<script lang="ts">
  import BarList from "../tegel/ui/BarList.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Stat from "../tegel/ui/Stat.svelte";
  import { t } from "../workspace";
  import { api, type Filter } from "./api";
  import { quantile } from "./csv";
  import { nameOf } from "./names.svelte";
  import { taskLink } from "./nav";
  import Report from "./Report.svelte";
  import { days, tasks } from "./words";

  let { filter }: { filter: Filter } = $props();

  const load = new Load(() => api.reportAging({ filter }));
  const list = $derived(load.data ?? []);
  type Row = (typeof list)[number];
  const state = (a: Row) => (a.category === "blocked" ? t("Blocked") : t("In progress"));
  const who = (a: Row) => (a.assigneeId ? nameOf(a.assigneeId) : t("Unassigned"));
</script>

<div class="ui-stats">
  <Stat label={t("In progress or blocked")} value={tasks(list.length)} sub={t("{blocked} blocked", { blocked: list.filter((a) => a.category === "blocked").length })} />
  <Stat label={t("Oldest")} value={list[0] ? days(list[0].days) : "–"} sub={list[0]?.key} />
  <Stat label={t("Median age")} value={days(quantile(list.map((a) => a.days), 0.5))} sub={t("since work on it started")} />
</div>
<Report
  title={t("Aging work in progress")}
  read={t("Open work by how long ago it was started, the oldest first. Old work is often stuck: ask what it needs.")}
  file="aging-work"
  head={[t("Task"), t("Title"), t("Status"), t("Assignee"), t("Since"), t("Days")]}
  rows={list.map((a) => [a.key, a.title, state(a), a.assigneeId ? nameOf(a.assigneeId) : "", a.since.slice(0, 10), a.days])}
  error={load.error}
>
  {#if load.data && !list.length}<p class="ui-muted">{t("Nothing in progress.")}</p>
  {:else}<BarList label={t("Aging work in progress")} format={days} items={list.slice(0, 40).map((a) => ({ name: `${a.key} ${a.title}`, value: a.days, href: taskLink(a.key), note: `${state(a)} · ${who(a)}` }))} />{/if}
</Report>
