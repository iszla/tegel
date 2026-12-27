<!-- @component The reports, over the same project, days and kinds of tasks. -->
<script lang="ts">
  import Checkbox from "../tegel/ui/Checkbox.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import SubNav from "../tegel/ui/SubNav.svelte";
  import { isoDay, link, msg, t, title } from "../workspace";
  import { and, leaf, type Filter } from "./api";
  import { catalog } from "./catalog.svelte";
  import Keys from "./Keys.svelte";
  import { periods } from "./lists.svelte";
  import ReportAging from "./ReportAging.svelte";
  import ReportFlow from "./ReportFlow.svelte";
  import ReportPlanned from "./ReportPlanned.svelte";
  import ReportThroughput from "./ReportThroughput.svelte";
  import ReportTime from "./ReportTime.svelte";
  import ReportWorklogs from "./ReportWorklogs.svelte";
  import { range } from "./words";

  let { kind = "flow" }: { kind?: string } = $props();

  const groups = [
    { name: msg("Flow"), kinds: { flow: msg("Cumulative flow"), cycle: msg("Cycle and lead time"), aging: msg("Aging work in progress") } },
    { name: msg("Delivery"), kinds: { burnup: msg("Burn-up"), throughput: msg("Throughput"), planned: msg("Planned and delivered") } },
    { name: msg("Time"), kinds: { worklogs: msg("Logged time") } },
  ];
  const at = (kind: string) => link(`tracker/reports/${kind}`);
  title(() => t("Task reports"));

  let project = $state("");
  let dates = $state("90");
  let workOnly = $state(true);
  const today = isoDay();
  const period = $derived(periods.list.find((p) => p.id === dates));
  const from = $derived(period?.start ?? isoDay(1 - Number(dates)));
  const to = $derived(period && period.end < today ? period.end : today);
  const filter = $derived<Filter>(
    and(...(project ? [leaf("project", project)] : []), ...(workOnly && catalog.planning.length ? [{ op: "not" as const, children: [leaf("type", ...catalog.planning.map((x) => x.id))] }] : [])),
  );
  const sub = $derived([catalog.project(project)?.name ?? t("All projects you can see"), workOnly && t("without planning types such as epics"), range(from, to)].filter(Boolean).join(" · "));
</script>

<div class="ui-stack">
  <PageHead title={t("Task reports")} {sub}>
    <span class="chosen"><Select aria-label={t("Project")} bind:value={project} options={[{ value: "", label: t("All projects") }, ...catalog.projects.map((p) => ({ value: p.id, label: p.name }))]} /></span>
    <span class="chosen"><Select aria-label={t("Dates")} bind:value={dates} options={[{ value: "30", label: t("Last 30 days") }, { value: "90", label: t("Last 90 days") }, { value: "365", label: t(msg("Last year", "365 days")) }, ...periods.list.map((p) => ({ value: p.id, label: p.name }))]} /></span>
    <Checkbox bind:checked={workOnly}>{t("Without planning types")}</Checkbox>
  </PageHead>
  <SubNav label={t("Reports")} path={at(kind)} groups={groups.map((g) => ({ label: t(g.name), items: Object.entries(g.kinds).map(([id, name]) => ({ href: at(id), label: t(name) })) }))}>
    {#if kind === "cycle"}<ReportTime {filter} {from} {to} />
    {:else if kind === "aging"}<ReportAging {filter} />
    {:else if kind === "throughput"}<ReportThroughput {filter} {from} {to} />
    {:else if kind === "planned"}<ReportPlanned {filter} />
    {:else if kind === "worklogs"}<ReportWorklogs {project} {from} {to} />
    {:else}<ReportFlow burnup={kind === "burnup"} {filter} {from} {to} />{/if}
  </SubNav>
</div>
<Keys />

<style>
  .chosen {
    max-width: 12rem;
  }
</style>
