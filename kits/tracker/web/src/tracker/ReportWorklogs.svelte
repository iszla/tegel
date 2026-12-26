<!-- @component The hours in a project, per epic and person. Its leads may see them. -->
<script lang="ts">
  import Download from "@lucide/svelte/icons/download";
  import Button from "../tegel/ui/Button.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Stat from "../tegel/ui/Stat.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import { format, t, tenantPrefix } from "../workspace";
  import { api, leaf } from "./api";
  import { catalog } from "./catalog.svelte";
  import { nameOf } from "./names.svelte";
  import { range } from "./words";

  let { project, from, to }: { project: string; from: string; to: string } = $props();

  const load = new Load(async () => {
    if (!project) return;
    const list = await api.projectWorklogs(project, from, to);
    const epics = [...new Set(list.map((e) => e.taskId ?? ""))];
    const ids = epics.filter(Boolean);
    const tasks = ids.length ? await api.query({ filter: leaf("id", ...ids), archived: true }) : [];
    return { list, epics, tasks };
  });
  const list = $derived(load.data?.list ?? []);
  const epics = $derived(load.data?.epics ?? []);
  const people = $derived([...new Set(list.map((e) => e.userId))]);
  const hours = (of: typeof list) => format.number(Math.round((of.reduce((n, e) => n + e.minutes, 0) / 60) * 100) / 100);
  function name(epic: string) {
    const task = load.data?.tasks.find((x) => x.id === epic);
    return task ? `${task.key} ${task.title}` : epic ? "…" : t("No epic");
  }
</script>

{#if !project}
  <Empty title={t("Logged time")}>{t("Pick a project above: a project's leads see everyone's time there.")}</Empty>
{:else if load.error}<Failure text={load.error} />
{:else if load.data}
  <div class="ui-stats">
    <Stat label={t("Logged")} value={`${hours(list)} h`} sub={`${catalog.project(project)?.name}, ${range(from, to)}`} />
    <Stat label={t("People")} value={String(people.length)} sub={t("{n, plural, one {on # epic} other {on # epics}}", { n: epics.length })} />
  </div>
  <Section title={t("Logged time")} sub={t("Hours per epic and person. “No epic” is time on work outside any epic.")}>
    {#snippet actions()}<Button href="{tenantPrefix()}/api/tracker/projects/{encodeURIComponent(project)}/worklogs.csv?from={from}&to={to}" download><Download class="ui-icon" />{t("CSV, one row per entry")}</Button>{/snippet}
    {#if list.length}
      <Table label={t("Logged time")}>
        <thead><tr><th>{t("Epic")}</th>{#each people as id (id)}<th class="ui-end">{nameOf(id)}</th>{/each}<th class="ui-end">{t("Total")}</th></tr></thead>
        <tbody>
          {#each epics as epic (epic)}
            {const own = $derived(list.filter((e) => (e.taskId ?? "") === epic))}
            <tr>
              <td>{name(epic)}</td>
              {#each people as id (id)}{const theirs = $derived(own.filter((e) => e.userId === id))}<td class="ui-end">{theirs.length ? hours(theirs) : ""}</td>{/each}
              <td class="ui-end"><b>{hours(own)}</b></td>
            </tr>
          {/each}
        </tbody>
      </Table>
    {:else}<p class="ui-muted">{t("No time logged in this range.")}</p>{/if}
  </Section>
{/if}
