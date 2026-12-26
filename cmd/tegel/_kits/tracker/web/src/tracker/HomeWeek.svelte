<!-- @component The hours the reader logged this week. -->
<script lang="ts">
  import ColumnChart from "../tegel/ui/ColumnChart.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { format, isoDay, link, t } from "../workspace";
  import { api } from "./api";
  import { catalog } from "./catalog.svelte";
  import { addDays, formatDuration, monday } from "./days";
  import { weekday } from "./words";

  const start = monday(isoDay());
  const on = $derived(catalog.projects.some((p) => p.worklogs && !p.archived));
  const load = new Load(async () => (on ? await api.myWorklogs(start, addDays(start, 6)) : undefined));
  const minutes = (day: string) => (load.data ?? []).filter((e) => e.day === day).reduce((n, e) => n + e.minutes, 0);
  const days = Array.from({ length: 7 }, (_, i) => addDays(start, i));
  // The weekend is there when somebody worked in it.
  const shown = $derived(days.filter((day, i) => i < 5 || minutes(days[5]) || minutes(day)));
  const time = (n: number) => formatDuration(n) || "0 h";
</script>

{#if load.data}
  <Section title={t("My week")} sub={t("{sum} logged", { sum: time(load.data.reduce((n, e) => n + e.minutes, 0)) })}>
    {#snippet actions()}<a class="ui-link" href={link("tracker/week")}>{t("Log time")}</a>{/snippet}
    <ColumnChart label={t("Hours per day")} series={[t("Hours")]} height="6rem" format={(h) => `${format.number(Math.round(h * 10) / 10)} h`} data={shown.map((day) => ({ name: weekday(day).split(/[ ,]/)[0], title: weekday(day), values: [minutes(day) / 60] }))} />
  </Section>
{/if}
