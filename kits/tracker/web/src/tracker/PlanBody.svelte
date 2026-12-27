<!-- @component What is planned for a period. A task is dragged here from the backlog, or added with its button. -->
<script lang="ts">
  import Aside from "../tegel/ui/Aside.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Card from "../tegel/ui/Card.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import ProgressBar from "../tegel/ui/ProgressBar.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { format, msg, t } from "../workspace";
  import { api, type Patch, type Period, type Plan, type Task } from "./api";
  import { attempt } from "./attempt";
  import Backlog from "./Backlog.svelte";
  import { catalog } from "./catalog.svelte";
  import Face from "./Face.svelte";
  import InPlace from "./InPlace.svelte";
  import { peekLink } from "./nav";
  import ProjectMark from "./ProjectMark.svelte";
  import { groupBy } from "./rows";
  import Status from "./Status.svelte";
  import TaskName from "./TaskName.svelte";
  import { num, points, tasks as amount } from "./words";

  let { plan, period, changed }: { plan: Plan; period: Period; changed: () => Promise<unknown> } = $props();

  const tasks = $derived(plan.tasks ?? []);
  const byProject = $derived([...groupBy(tasks, (x) => x.projectId)]);
  let dragged = $state.raw<Task>();
  let over = $state(false);

  async function change(task: Task, patch: Patch) {
    await attempt(() => api.update(task.id, patch));
    await changed();
  }
  const planned = (task: Task) => void change(task, { periodId: period.id });
</script>

<Section title={t("Planned against what usually gets done")} sub={t("as a guide: you can plan more")}>
  {#if plan.projects?.length}
    <div class="loads">
      {#each plan.projects as l (l.projectId)}
        {const more = $derived(l.committed - l.capacity)}
        <Card>
          <div class="load">
            <span class="ui-row"><ProjectMark id={l.projectId} /><b>{catalog.project(l.projectId)?.name}</b></span>
            {#if l.capacity > 0}
              <ProgressBar label={t("{committed} of about {usual}", { committed: num(l.committed), usual: points(Math.round(l.capacity)) })} value={l.committed / l.capacity} text={format.percent(Math.round((l.committed / l.capacity) * 100) / 100)} tone={more > 0 ? "warn" : "accent"} />
              <span class={["note", more > 0 ? "over" : "ui-muted"]}>{more > 0 ? t("{extra} more than usually gets done", { extra: points(more) }) : t("{done} of {committed} done", { done: num(l.done), committed: points(l.committed) })}</span>
            {:else}
              <span>{points(l.committed)}</span>
              <span class="note ui-muted">{t("No finished work in earlier periods to compare with")}</span>
            {/if}
          </div>
        </Card>
      {/each}
    </div>
  {:else}<p class="ui-muted">{t("Nothing is planned for this period yet. Add tasks from the backlog.")}</p>{/if}
</Section>

<Aside>
  <!-- The buttons in the backlog do the same, for who has no mouse. -->
  <div
    role="presentation"
    class={["plan", dragged && "ready", over && "over"]}
    ondragover={(event) => { if (dragged) { event.preventDefault(); over = true; } }}
    ondragleave={(event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) over = false; }}
    ondrop={(event) => { event.preventDefault(); over = false; if (dragged) planned(dragged); dragged = undefined; }}
  >
    {#if tasks.length}
      <Table label={t("Planned for {name}", { name: period.name })}>
        <thead><tr><th>{t("Task")}</th><th>{t("Assignee")}</th><th class="ui-end">{t("Estimate")}</th><th>{t("Start")}</th><th>{t(msg("Due", "a task"))}</th><th>{t("Status")}</th><th><span class="ui-hidden">{t("Remove")}</span></th></tr></thead>
        {#each byProject as [project, list] (project)}
          <tbody>
            <tr>
              <th colspan="7" scope="rowgroup"><span class="ui-row"><ProjectMark id={project} />{catalog.project(project)?.name}<span class="note ui-muted">{amount(list.length)} · {points(list.reduce((n, x) => n + x.estimate, 0))}</span></span></th>
            </tr>
            {#each list as x (x.id)}
              <tr>
                <td class="task"><TaskName task={x} href={peekLink(x.key)} row /></td>
                <td>{#if x.assigneeId}<Face id={x.assigneeId} />{/if}</td>
                <td class="ui-end">{x.size || (x.estimate ? num(x.estimate) : "")}</td>
                <td class="ui-tight"><InPlace label={t("Start of {key}", { key: x.key })} kind="date" value={x.start} onsave={(start) => change(x, { start })} /></td>
                <td class="ui-tight">
                  <InPlace label={t("Due date of {key}", { key: x.key })} kind="date" value={x.due} onsave={(due) => change(x, { due })} />
                  {#if plan.late?.includes(x.id)}<Tag tone="warn" text={t("after {day}", { day: format.shortDate(period.end) })} />{/if}
                </td>
                <td class="status"><Status task={x} /></td>
                <td class="ui-tight"><Button small square variant="ghost" aria-label={t("Take {key} out of {period}", { key: x.key, period: period.name })} onclick={() => void change(x, { periodId: "" })}><Icon name="x" /></Button></td>
              </tr>
            {/each}
          </tbody>
        {/each}
      </Table>
    {:else}<p class="empty ui-muted">{t("Drag tasks here from the backlog")}</p>{/if}
  </div>
  {#snippet side()}<Backlog {period} version={tasks.length} onadd={planned} ondrag={(task) => { dragged = task; }} />{/snippet}
</Aside>

<style>
  .loads {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 17rem), 1fr));
    gap: var(--ui-space);
  }
  .load {
    display: grid;
    gap: 0.5rem;
  }
  .note {
    font-size: var(--ui-small);
    font-weight: 400;
  }
  .note.over {
    color: var(--warn);
    font-weight: 500;
  }
  .plan {
    border-radius: var(--radius-lg);
  }
  .ready {
    outline: 2px dashed var(--line-strong);
    outline-offset: 4px;
  }
  .plan.over {
    outline-color: var(--accent);
    background: var(--accent-soft);
  }
  .task {
    min-width: 19rem;
  }
  .status {
    white-space: nowrap;
  }
  .empty {
    padding: 3rem 1rem;
    border: 1px dashed var(--line-strong);
    border-radius: var(--radius-lg);
    text-align: center;
  }
</style>
