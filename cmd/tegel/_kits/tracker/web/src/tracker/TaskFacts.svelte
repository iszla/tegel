<!-- @component A task's properties. `short` leaves out what the panel beside a list has no room for. -->
<script lang="ts">
  import Eye from "@lucide/svelte/icons/eye";
  import EyeOff from "@lucide/svelte/icons/eye-off";
  import Button from "../tegel/ui/Button.svelte";
  import Fact from "../tegel/ui/Fact.svelte";
  import Facts from "../tegel/ui/Facts.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { format, link, msg, t, workspace } from "../workspace";
  import { api, type Patch, type Task } from "./api";
  import { catalog } from "./catalog.svelte";
  import { findPeople, findTasks, projectChoices, statusChoices, typeChoices } from "./choices";
  import { formatDuration } from "./days";
  import Face from "./Face.svelte";
  import FactPick from "./FactPick.svelte";
  import FieldFact from "./FieldFact.svelte";
  import { fieldsFor, fieldsOf } from "./fields.svelte";
  import InPlace from "./InPlace.svelte";
  import Labels from "./Labels.svelte";
  import { periods } from "./lists.svelte";
  import { Prefs } from "./prefs.svelte";
  import ProjectMark from "./ProjectMark.svelte";
  import Status from "./Status.svelte";
  import TypeIcon from "./TypeIcon.svelte";
  import { categories } from "./words";

  let { task, parent, watchers, short = false, change, run }: { task: Task; parent?: Task; watchers: string[]; short?: boolean; change: (patch: Patch) => Promise<unknown>; run: (what: () => Promise<unknown>) => Promise<unknown> } = $props();

  const editable = $derived(!task.archived);
  const project = $derived(catalog.project(task.projectId));
  const type = $derived(catalog.type(task.typeId));
  const scheme = $derived(project?.estimates ?? "points");
  const period = $derived(periods.list.find((p) => p.id === task.periodId));
  const late = $derived(period && task.due > period.end ? period : undefined);
  const watching = $derived(watchers.includes(workspace.me.id));
  const above = $derived(catalog.types.filter((x) => x.level <= (type?.level ?? 0)).map((x) => x.id));

  const prefs = new Prefs(() => "detail", { showEmpty: false });
  const fields = $derived(fieldsFor(fieldsOf([task.projectId]), task.projectId, task.typeId));
  const filled = (id: string) => !!task.fields?.[id]?.length;
  const empty = $derived(fields.filter((f) => !filled(f.id)).length);

  // Time is logged in My week, on tasks of a planning type.
  const logged = new Load(async () => (void task.version, project?.worklogs && type?.planning ? (await api.worklogTotal(task.id)).minutes : undefined));
</script>

{#snippet none()}<span class="ui-muted">{t("None")}</span>{/snippet}
{#snippet day(label: string, value: string, name: string, key: "start" | "due")}
  <Fact {label}>
    {#if editable}<InPlace label={name} kind="date" {value} onsave={(v) => change({ [key]: v })} />
    {:else if value}{format.shortDate(value)}{:else}<span class="ui-muted">{t(msg("None", "a date"))}</span>{/if}
    {#if key === "due" && late}<Tag tone="warn" text={t("after {day}", { day: format.shortDate(late.end) })} />{/if}
  </Fact>
{/snippet}

<Facts>
  <FactPick label={t("Status")} value={task.statusId} {editable} choices={statusChoices().map((s) => ({ ...s, hint: s.category && t(categories[s.category]) }))} onpick={(statusId) => change({ statusId })}><Status {task} /></FactPick>
  <FactPick label={t("Assignee")} value={task.assigneeId} {editable} search={findPeople} onpick={(assigneeId) => change({ assigneeId })}><Face id={task.assigneeId} named /></FactPick>
  {#if scheme === "sizes"}
    <FactPick label={t("Size")} value={task.size} {editable} choices={[{ id: "", label: t("None") }, ...catalog.sizes.map((s) => ({ id: s.id, label: s.id, hint: format.number(s.value) }))]} onpick={(size) => change({ size })}>
      {#if task.size}{task.size}{:else}{@render none()}{/if}
    </FactPick>
  {:else if scheme === "points"}
    <Fact label={t("Estimate")}>
      {#if editable}<InPlace label={t("Estimate in points")} kind="number" value={task.estimate ? String(task.estimate) : ""} placeholder={t("None")} onsave={(v) => change({ estimate: Number(v) })} />
      {:else if task.estimate}{format.number(task.estimate)}{:else}{@render none()}{/if}
    </Fact>
  {/if}
  {#if editable || task.labels?.length}
    <Fact label={t("Labels")}><Labels labels={task.labels ?? []} {editable} onsave={(labels) => run(() => api.setLabels(task.id, labels))} /></Fact>
  {/if}
  {#if periods.list.length || task.periodId}
    <FactPick label={t("Period")} value={task.periodId} {editable} choices={[{ id: "", label: t("None") }, ...periods.list.map((p) => ({ id: p.id, label: p.name }))]} onpick={(periodId) => change({ periodId })}>
      {#if period}{period.name}{:else}{@render none()}{/if}
    </FactPick>
    {#if !short}
      {@render day(t("Start"), task.start, t("Planned start"), "start")}
      {@render day(t(msg("Due", "a task")), task.due, t("Due date"), "due")}
    {/if}
  {/if}
  {#if logged.data !== undefined}
    <Fact label={t("Logged")}><span class="ui-row">{#if logged.data}{formatDuration(logged.data)}{:else}<span class="ui-muted">{t("Nothing yet")}</span>{/if}<a class="ui-link" href={link("tracker/week")}>{t("My week")}</a></span></Fact>
  {/if}
  {#if !short}
    <FactPick label={t("Type")} value={task.typeId} {editable} choices={typeChoices()} onpick={(typeId) => change({ typeId })}><TypeIcon id={task.typeId} />{type?.name}</FactPick>
    <FactPick label={t("Belongs to")} value={task.parentId} {editable} search={async (text) => (await findTasks(text, above, t("Top level"))).filter((x) => x.id !== task.id)} onpick={(parentId) => change({ parentId })}>
      {#if parent}<TypeIcon id={parent.typeId} />{parent.key} {parent.title}{:else}<span class="ui-muted">{task.parentHidden ? t("A task you can't see") : t("Top level")}</span>{/if}
    </FactPick>
    <FactPick label={t("Project")} value={task.projectId} {editable} choices={projectChoices()} onpick={(projectId) => change({ projectId })}><ProjectMark id={task.projectId} />{project?.name ?? t("(hidden)")}</FactPick>
  {/if}
</Facts>
{#if !short}
  {#if fields.length}
    <Section title={t("Fields")} level={3}>
      <Facts>
        {#each fields as field (field.id)}
          {#if prefs.value.showEmpty || filled(field.id)}<FieldFact {field} values={task.fields?.[field.id] ?? []} {editable} onsave={(values) => change({ fields: { [field.id]: values } })} />{/if}
        {/each}
      </Facts>
      {#if empty}
        <div><Button small variant="ghost" onclick={() => prefs.change({ showEmpty: !prefs.value.showEmpty })}>{prefs.value.showEmpty ? t("Hide empty fields") : t("{empty, plural, one {Show # empty field} other {Show # empty fields}}", { empty })}</Button></div>
      {/if}
    </Section>
  {/if}
  <Section title={t("People and time")} level={3}>
    <Facts>
      <Fact label={t("Reporter")}><Face id={task.reporterId} named /></Fact>
      <Fact label={t("Followers")}>
        <span class="ui-row">
          {#each watchers as id (id)}<Face {id} />{/each}
          <Button small variant="ghost" onclick={() => run(() => api.watch(task.id, !watching))}>{#if watching}<EyeOff class="ui-icon" />{t("Stop following")}{:else}<Eye class="ui-icon" />{t("Follow")}{/if}</Button>
        </span>
      </Fact>
      <Fact label={t("Created")} value={format.date(task.created)} />
    </Facts>
  </Section>
{/if}
