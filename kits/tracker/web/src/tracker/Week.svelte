<!-- @component My week: the reader's time per epic and day, changed in place. Projects that log time have a row for work outside any epic. -->
<script lang="ts">
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import PeriodNav from "../tegel/ui/PeriodNav.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import { isoDay, t, title } from "../workspace";
  import { api, leaf, type Worklog } from "./api";
  import { attempt } from "./attempt";
  import { catalog } from "./catalog.svelte";
  import { findTasks } from "./choices";
  import { addDays, formatDuration, monday } from "./days";
  import Keys from "./Keys.svelte";
  import { peekLink } from "./nav";
  import Peek from "./Peek.svelte";
  import Picker from "./Picker.svelte";
  import ProjectMark from "./ProjectMark.svelte";
  import TaskName from "./TaskName.svelte";
  import TimeCell from "./TimeCell.svelte";
  import { weekday } from "./words";

  title(() => t("My week"));
  let start = $state(monday(isoDay()));
  const days = $derived(Array.from({ length: 7 }, (_, i) => addDays(start, i)));
  const projects = $derived(catalog.projects.filter((p) => p.worklogs && !p.archived));
  const load = new Load(() => api.myWorklogs(start, addDays(start, 6)));
  const entries = $derived(load.data ?? []);
  /** Epics that were added, and have no time yet. */
  let extra = $derived<string[]>((void start, []));

  const epics = $derived([...new Set([...entries.flatMap((e) => e.taskId || []), ...extra])]);
  const wanted = $derived(epics.join(","));
  const tasks = new Load(async () => (wanted ? await api.query({ filter: leaf("id", ...wanted.split(",")), archived: true }) : []));
  // The weekend is there when somebody worked in it.
  const shown = $derived(entries.some((e) => e.day >= days[5]) ? days : days.slice(0, 5));

  type Row = { key: string; task?: string; project?: string };
  const rows = $derived<Row[]>([...epics.map((task) => ({ key: task, task })), ...projects.map((p) => ({ key: p.id, project: p.id }))]);
  const mine = (row: Row) => (e: Worklog) => (row.task ? e.taskId === row.task : !e.taskId && e.projectId === row.project);
  const sum = (list: Worklog[]) => list.reduce((n, e) => n + e.minutes, 0);
  const total = $derived(formatDuration(sum(entries)) || "0 h");

  async function save(row: Row, day: string, minutes: number) {
    await attempt(() => api.logTime({ day, taskId: row.task, projectId: row.project, minutes }));
    await load.reload();
  }
  let grid = $state<HTMLElement>();
  const move = (row: number, column: number) => grid?.querySelector<HTMLInputElement>(`[data-cell="${row}:${column}"]`)?.focus();
  const findEpics = async (text: string) => (await findTasks(text, catalog.planning.map((x) => x.id), "", leaf("project", ...projects.map((p) => p.id)), leaf("category", "todo", "in_progress", "blocked"))).filter((x) => !epics.includes(x.id));
</script>

{#snippet add()}<Icon name="plus" />{t("Add an epic")}{/snippet}

<div class="ui-stack">
  <PageHead title={t("My week")} sub={t("{sum} logged", { sum: total })}><PeriodNav kind="week" bind:value={start} /></PageHead>
  <Failure text={load.error} onretry={load.reload} />
  {#if !projects.length}
    <Empty title={t("No project logs time. A project's lead turns it on in the project's settings.")} />
  {:else if load.data}
    <!-- Not before the times are there: the rows would move while somebody types. -->
    <div bind:this={grid}>
      <Table label={t("My week")}>
        <thead><tr><th>{t("Epic")}</th>{#each shown as day (day)}<th class="ui-end">{weekday(day)}</th>{/each}<th class="ui-end">{t("Total")}</th></tr></thead>
        <tbody>
          {#each rows as row, r (row.key)}
            {const task = $derived(tasks.data?.find((x) => x.id === row.task))}
            {const list = $derived(entries.filter(mine(row)))}
            {const project = $derived(catalog.project(task?.projectId ?? row.project ?? ""))}
            <tr>
              <td class="epic">
                {#if row.project}<span class="ui-row"><ProjectMark id={row.project} />{t("No epic")}<span class="ui-muted">{project?.name}</span></span>
                {:else if task}<TaskName {task} href={peekLink(task.key)} />{:else}…{/if}
              </td>
              {#each shown as day, c (day)}
                <td class="cell">
                  <TimeCell minutes={sum(list.filter((e) => e.day === day))} cell="{r}:{c}" label={`${task?.key ?? `${project?.name}, ${t("No epic")}`}, ${weekday(day)}`} onsave={(minutes) => void save(row, day, minutes)} onmove={(down, right) => move(r + down, c + right)} />
                </td>
              {/each}
              <td class="ui-end sum"><b>{formatDuration(sum(list))}</b></td>
            </tr>
          {/each}
        </tbody>
        <tfoot><tr><th scope="row">{t("Total")}</th>{#each shown as day (day)}<td class="ui-end sum">{formatDuration(sum(entries.filter((e) => e.day === day)))}</td>{/each}<td class="ui-end sum"><b>{total}</b></td></tr></tfoot>
      </Table>
    </div>
    <div><Picker label={t("Add an epic")} button={add} search={findEpics} align="start" onpick={(epic) => { extra = [...extra, epic.id]; }} /></div>
  {/if}
  <p class="ui-muted">{t("Time is logged per epic. Go to a cell, type 90m, 1.5h or 1h 30m, and press Enter. Empty a cell to take the time away. “No epic” is for tasks outside any epic.")}</p>
</div>
<Peek />
<Keys />

<style>
  .epic {
    min-width: 14rem;
  }
  .cell {
    min-width: 6.75rem;
    padding-inline: 0.2rem;
  }
  .sum {
    white-space: nowrap;
  }
</style>
