<!-- @component The larger tasks over time, with those under them, from their start to when they are due. -->
<script lang="ts">
  import { SvelteSet } from "svelte/reactivity";
  import Button from "../tegel/ui/Button.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import { format, isoDay, onLive, t, title } from "../workspace";
  import { and, api, leaf } from "./api";
  import { catalog } from "./catalog.svelte";
  import { addDays, addMonths } from "./days";
  import Face from "./Face.svelte";
  import Keys from "./Keys.svelte";
  import { periods } from "./lists.svelte";
  import { peekLink } from "./nav";
  import Peek from "./Peek.svelte";
  import RoadmapTime, { HEAD, ROW } from "./RoadmapTime.svelte";
  import { treeRows } from "./rows";
  import TaskName from "./TaskName.svelte";

  title(() => t("Roadmap"));
  const months = { month: 2, quarter: 6, year: 12 };
  let zoom = $state<keyof typeof months>("quarter");
  let project = $state("");
  const today = isoDay();
  const current = $derived(periods.list.find((p) => p.start <= today && today <= p.end));
  let start = $derived(addMonths(current?.start ?? today, 0));
  const end = $derived(addMonths(start, months[zoom]));

  const load = new Load(async () => {
    const types = catalog.planning.map((x) => x.id);
    if (!types.length) return [];
    const found = await api.query({ filter: and(leaf("type", ...types), ...(project ? [leaf("project", project)] : [])), limit: 2000 });
    return found.sort((a, b) => (a.start || a.due || "9").localeCompare(b.start || b.due || "9") || a.key.localeCompare(b.key, undefined, { numeric: true }));
  });
  onLive("tasks", () => void load.reload());
  const folded = new SvelteSet<string>();
  const rows = $derived(treeRows(load.data ?? [], [], folded));

  // Which of the rows block each other.
  const shown = $derived(rows.slice(0, 80).map((r) => r.task.id).join(","));
  const blocks = new Load(async () => {
    const ids = shown.split(",").filter(Boolean);
    const all = await Promise.all(ids.map((id) => api.links(id).catch(() => undefined)));
    return all.flatMap((found, i) => (found?.links ?? []).filter((l) => l.kind === "blocks" && ids.includes(l.taskId)).map((l) => ({ from: ids[i], to: l.taskId })));
  });

  const planning = $derived(catalog.planning.map((x) => x.name).join(", "));
  const sub = $derived([planning, `${format.month(start)} – ${format.month(addDays(end, -1))}`].filter(Boolean).join(" · "));
  const step = $derived(Math.max(1, months[zoom] / 2));
</script>

<div class="ui-stack" data-full-width>
  <PageHead title={t("Roadmap")} {sub}>
    <Button square aria-label={t("Earlier")} onclick={() => { start = addMonths(start, -step); }}><Icon name="left" /></Button>
    <Button onclick={() => { start = addMonths(current?.start ?? today, 0); }}>{t("Today")}</Button>
    <Button square aria-label={t("Later")} onclick={() => { start = addMonths(start, step); }}><Icon name="right" /></Button>
    <Choice label={t("Zoom")} bind:value={zoom} options={[{ value: "month", label: t("Month") }, { value: "quarter", label: t("Quarter") }, { value: "year", label: t("Year") }]} />
    <span class="project"><Select aria-label={t("Project")} bind:value={project} options={[{ value: "", label: t("All projects") }, ...catalog.projects.map((p) => ({ value: p.id, label: p.name }))]} /></span>
  </PageHead>
  <Failure text={load.error} onretry={load.reload} />
  {#if load.data && !rows.length}
    <Empty title={t("Nothing to show yet.")}>{planning ? t("The roadmap has tasks of the types {planning}.", { planning }) : t("The roadmap has tasks of planning types, and there are no such types.")}</Empty>
  {:else if rows.length}
    <ul class="legend">
      <li><i class="bar"></i>{t("Start to due date; the fill is progress")}</li>
      <li><i class="bar faint"></i>{t("Only a target period")}</li>
      <li><i class="line"></i>{t("Blocks")}</li>
      <li><i class="line late"></i>{t("Blocker ends after the blocked work starts")}</li>
    </ul>
    <div class="roadmap" style:--row="{ROW}px" style:--head="{HEAD}px" role="region" aria-label={t("Roadmap")}>
      <ul class="tasks">
        {#each rows as { task, depth, under } (task.id)}
          <li style:padding-inline-start="{0.25 + depth * 1.4}rem">
            <span class="fold">{#if under}<Button small square variant="ghost" aria-expanded={!folded.has(task.id)} aria-label={folded.has(task.id) ? t("Expand") : t("Collapse")} onclick={() => void (folded.delete(task.id) || folded.add(task.id))}><Icon name={folded.has(task.id) ? "right" : "down"} /></Button>{/if}</span>
            <span class="name"><TaskName {task} href={peekLink(task.key)} /></span>
            {#if folded.has(task.id)}<span class="ui-muted">{t("{n} more", { n: under })}</span>{/if}
            {#if task.assigneeId}<Face id={task.assigneeId} />{/if}
          </li>
        {/each}
      </ul>
      <RoadmapTime {rows} {start} {end} periods={periods.list} blocks={blocks.data ?? []} short={zoom === "year"} changed={load.reload} />
    </div>
    <p class="ui-muted">{t("Drag a bar or its ends to change dates.")}</p>
  {/if}
</div>
<Peek />
<Keys />

<style>
  .project {
    max-width: 12rem;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem 1.25rem;
    color: var(--muted);
    font-size: var(--ui-small);
    list-style: none;
  }
  .legend li {
    display: flex;
    align-items: center;
    gap: 0.45rem;
  }
  .bar {
    width: 1rem;
    height: 0.7rem;
    border: 1px solid var(--accent);
    border-radius: 3px;
    background: var(--accent-soft);
  }
  .faint {
    border: 1px dashed var(--line-strong);
    background: none;
  }
  .line {
    width: 1rem;
    border-top: 1.5px solid var(--icon);
  }
  .late {
    border-top: 1.5px dashed var(--bad);
  }
  .roadmap {
    display: grid;
    grid-template-columns: minmax(14rem, 24rem) minmax(34rem, 1fr);
    border: 1px solid var(--line);
    border-radius: var(--radius-lg);
    background: var(--surface);
    overflow-x: auto;
  }
  /* The names stay while the time scrolls. */
  .tasks {
    position: sticky;
    inset-inline-start: 0;
    z-index: 2;
    padding-top: var(--head);
    border-inline-end: 1px solid var(--line);
    background: var(--surface);
    list-style: none;
  }
  .tasks li {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    height: var(--row);
    padding-inline-end: 0.75rem;
    border-top: 1px solid var(--line);
  }
  .fold {
    flex: none;
    width: 1.75rem;
  }
  .name {
    flex: 1;
    min-width: 0;
  }
  .name :global(.title) {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  @media (max-width: 40rem) {
    .roadmap {
      grid-template-columns: 11rem 34rem;
    }
    .tasks li :global(.key),
    .tasks li :global(.blocked) {
      display: none;
    }
  }
</style>
