<!-- @component Every task, as a tree or a flat list. The filters are in the address, so that a list can be shared and saved. -->
<script lang="ts">
  import Columns3 from "@lucide/svelte/icons/columns-3";
  import { SvelteSet } from "svelte/reactivity";
  import BulkBar from "../tegel/ui/BulkBar.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Checkbox from "../tegel/ui/Checkbox.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Menu from "../tegel/ui/Menu.svelte";
  import MenuItem from "../tegel/ui/MenuItem.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import SearchInput from "../tegel/ui/SearchInput.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import { shortcuts } from "../tegel/ui/shortcuts";
  import Table from "../tegel/ui/Table.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { format, msg, onLive, setQuery, t, title, workspace } from "../workspace";
  import { api, leaf, type Patch, type Task } from "./api";
  import { catalog } from "./catalog.svelte";
  import { findPeople, statusChoices } from "./choices";
  import Face from "./Face.svelte";
  import { fieldsOf } from "./fields.svelte";
  import FieldValue from "./FieldValue.svelte";
  import Keys from "./Keys.svelte";
  import { filters, peeked, peekLink } from "./nav";
  import NoProjects from "./NoProjects.svelte";
  import Peek from "./Peek.svelte";
  import Picker from "./Picker.svelte";
  import { Prefs } from "./prefs.svelte";
  import Progress from "./Progress.svelte";
  import QuickTask from "./QuickTask.svelte";
  import { toFilter, treeRows, type Row } from "./rows";
  import SaveView from "./SaveView.svelte";
  import Status from "./Status.svelte";
  import TaskName from "./TaskName.svelte";
  import { categoryOptions, num, tasks as amount } from "./words";

  const MOST = 500;
  // The columns to choose from, and after them the projects' own fields as "field:<id>".
  const columns = { status: msg("Status"), assignee: msg("Assignee"), estimate: msg("Estimate"), progress: msg("Progress"), type: msg("Type"), project: msg("Project"), updated: msg("Updated") };
  const isColumn = (id: string): id is keyof typeof columns => id in columns;

  // As text, so that opening a task beside the list isn't another list.
  const asked = $derived(filters().toString());
  const q = $derived(new URLSearchParams(asked));
  const project = $derived(catalog.project(q.get("project") ?? ""));
  const archived = $derived(!!q.get("archived"));
  title(() => project?.name ?? t("Tasks"));

  const prefs = new Prefs<{ columns: string[]; mode: "tree" | "flat" }>(() => "list", { columns: ["status", "assignee", "estimate", "progress"], mode: "tree" });
  const tree = $derived(prefs.value.mode === "tree");
  const fields = $derived(fieldsOf(catalog.projects.map((p) => p.id)));
  const choices = $derived([...Object.keys(columns), ...[...fields.keys()].map((id) => `field:${id}`)]);
  // Those of fields that are gone, or hidden, are left out.
  const shown = $derived(choices.filter((id) => prefs.value.columns.includes(id)));
  const heading = (id: string) => {
    if (isColumn(id)) return t(columns[id]);
    const field = fields.get(id.slice(6));
    return field ? `${field.name} (${catalog.project(field.projectId)?.key ?? ""})` : "";
  };

  const load = new Load(async () => {
    const [filter, old, above] = [toFilter(q, workspace.me.id), archived, tree];
    const found = await api.query({ filter, archived: old, limit: MOST });
    // A tree also needs what is above a match without matching.
    const context: Task[] = [];
    const known = new Set(found.map((x) => x.id));
    const missing = (list: Task[]) => [...new Set(list.map((x) => x.parentId).filter((id) => id && !known.has(id)))];
    let ids = above ? missing(found) : [];
    for (let depth = 0; ids.length && depth < 6; depth++) {
      const more = await api.query({ filter: leaf("id", ...ids), archived: old, limit: MOST });
      for (const x of more) {
        context.push(x);
        known.add(x.id);
      }
      ids = missing(more);
    }
    return { found, context };
  });
  onLive("tasks", () => void load.reload());
  const labels = new Load(() => api.labels());

  const folded = new SvelteSet<string>();
  const selected = new SvelteSet<string>();
  const found = $derived(load.data?.found);
  const rows = $derived<Row[]>(!load.data ? [] : tree ? treeRows(load.data.found, load.data.context, folded) : load.data.found.map((task) => ({ task, depth: 0, context: false, under: 0 })));
  const flip = (set: SvelteSet<string>, id: string) => void (set.delete(id) || set.add(id));
  const show = (change: Record<string, string>) => {
    selected.clear();
    setQuery(change);
  };

  // What is done, is done to the selected ones, or else to the one the keyboard is at.
  let at = $state("");
  let menu = $state<"status" | "assignee">();
  const targets = $derived(rows.map((r) => r.task).filter((x) => (selected.size ? selected.has(x.id) : x.id === at)));

  async function act(what: string, change: (task: Task) => Promise<unknown>, back: (task: Task) => Promise<unknown>) {
    const list = targets;
    if (!list.length) return;
    try {
      await Promise.all(list.map(change));
      const undo = async () => {
        await Promise.all(list.map(back)).catch((e: Error) => toast.bad(e.message));
        await load.reload();
      };
      toast.ok(`${what}: ${amount(list.length)}`, { label: t("Undo"), run: () => void undo() });
    } catch (e) {
      toast.bad((e as Error).message);
    }
    await load.reload();
  }
  const set = (what: string, patch: Patch, old: (task: Task) => Patch) => act(what, (x) => api.update(x.id, patch), (x) => api.update(x.id, old(x)));
  async function archive() {
    const to = !archived;
    await act(to ? t("Archived") : t("Restored"), (x) => api.archive(x.id, to), (x) => api.archive(x.id, !to));
    selected.clear();
  }

  /** Moves the keyboard to another task, whose link then opens it with Enter. */
  function step(by: 1 | -1) {
    const i = rows.findIndex((r) => r.task.id === at);
    const next = rows[Math.min(Math.max(i + by, 0), rows.length - 1)];
    if (next) document.getElementById(`task-${next.task.id}`)?.focus();
  }
  const keys = $derived({
    j: () => step(1),
    k: () => step(-1),
    ArrowDown: () => step(1),
    ArrowUp: () => step(-1),
    ...(at && { x: () => flip(selected, at) }),
    ...(targets.length && !archived && { s: () => { menu = "status"; }, a: () => { menu = "assignee"; } }),
    ...(selected.size && !peeked() && { Escape: () => selected.clear() }),
  });
</script>

<svelte:window onkeydown={(event) => { if (!menu) shortcuts(keys)(event); }} />

{#snippet columnsButton()}<Columns3 class="ui-icon" />{t("Columns")}{/snippet}
{#snippet filter(name: string, label: string, any: string, options: { value: string; label: string }[])}
  <span class="filter"><Select aria-label={label} value={q.get(name) ?? ""} options={[{ value: "", label: any }, ...options]} onchange={(event) => show({ [name]: event.currentTarget.value })} /></span>
{/snippet}
{#snippet only(name: string, label: string)}
  <Checkbox checked={!!q.get(name)} onchange={(event) => show({ [name]: event.currentTarget.checked ? "1" : "" })}>{label}</Checkbox>
{/snippet}

<div class="ui-stack">
  <PageHead title={project?.name ?? t("Tasks")} sub={!found ? t("Loading…") : found.length >= MOST ? t("The first 500 tasks") : amount(found.length)}>
    {#if catalog.projects.length}
      <SaveView />
      <Choice label={t("List mode")} value={prefs.value.mode} options={[{ value: "tree", label: t("Tree") }, { value: "flat", label: t("Flat") }]} onchange={(mode) => prefs.change({ mode })} />
      <Menu button={columnsButton} align="end">
        {#each choices as id (id)}<MenuItem checked={shown.includes(id)} onclick={() => prefs.change({ columns: shown.includes(id) ? shown.filter((x) => x !== id) : [...shown, id] })}>{heading(id)}</MenuItem>{/each}
      </Menu>
    {/if}
  </PageHead>

  {#if !catalog.projects.length}<NoProjects />
  {:else}
    <div class="ui-row" role="search">
      <span class="text"><SearchInput label={t("Filter by text")} placeholder={t("Filter by text")} value={q.get("q") ?? ""} onsearch={(text) => show({ q: text })} /></span>
      {@render filter("project", t("Project"), t("All projects"), catalog.projects.map((p) => ({ value: p.id, label: `${p.key} · ${p.name}` })))}
      {@render filter("type", t("Type"), t("Any type"), catalog.types.map((x) => ({ value: x.id, label: x.name })))}
      {@render filter("category", t("State"), t("Any state"), categoryOptions())}
      {#if labels.data?.length || q.get("label")}
        {@render filter("label", t("Label"), t("Any label"), [...new Set([q.get("label") ?? "", ...(labels.data ?? []).map((l) => l.label)])].filter(Boolean).map((l) => ({ value: l, label: l })))}
      {/if}
      {@render only("mine", t("Assigned to me"))}
      {@render only("top", t("Top level only"))}
      {@render only("archived", t("Archived"))}
    </div>
    {#if !archived}<QuickTask project={project?.id} onadded={load.reload} />{/if}
    <Failure text={load.error} onretry={load.reload} />
    {#if found?.length === 0}<Empty icon="search" title={t("No tasks match these filters.")} />
    {:else if rows.length}
      <Table label={t("Tasks")}>
        <thead>
          <tr>
            <th class="ui-tight"><Checkbox aria-label={t("Select all")} checked={selected.size > 0 && rows.every((r) => selected.has(r.task.id))} indeterminate={selected.size > 0} onchange={() => { if (selected.size) selected.clear(); else for (const r of rows) selected.add(r.task.id); }} /></th>
            <th>{t("Task")}</th>
            {#each shown as id (id)}<th class={{ "ui-end": id === "estimate" }}>{heading(id)}</th>{/each}
          </tr>
        </thead>
        <tbody>
          {#each rows as { task: x, depth, context, under } (x.id)}
            <tr class={{ context }} aria-selected={selected.has(x.id)} onfocusin={() => { at = x.id; }}>
              <td class="ui-tight"><Checkbox aria-label={t("Select {key}", { key: x.key })} checked={selected.has(x.id)} onchange={() => flip(selected, x.id)} /></td>
              <td class="task">
                <span class="tree" style:padding-inline-start="{depth * 1.4}rem">
                  {#if tree}
                    <span class="fold ui-tight">{#if under}<Button small square variant="ghost" aria-expanded={!folded.has(x.id)} aria-label={folded.has(x.id) ? t("Expand") : t("Collapse")} onclick={() => flip(folded, x.id)}><Icon name={folded.has(x.id) ? "right" : "down"} /></Button>{/if}</span>
                  {/if}
                  <TaskName task={x} href={peekLink(x.key)} id="task-{x.id}" row />
                  {#if folded.has(x.id) && under}<span class="ui-muted">+{under}</span>{/if}
                </span>
              </td>
              {#each shown as id (id)}
                <td class={{ "ui-end": id === "estimate", short: true }}>
                  {#if id === "status"}<Status task={x} />
                  {:else if id === "assignee"}{#if x.assigneeId}<Face id={x.assigneeId} named />{/if}
                  {:else if id === "estimate"}{x.size || (x.estimate ? num(x.estimate) : "")}
                  {:else if id === "progress"}<Progress task={x} />
                  {:else if id === "type"}{catalog.type(x.typeId)?.name}
                  {:else if id === "project"}{catalog.project(x.projectId)?.key}
                  {:else if id === "updated"}{format.shortDate(x.updated)}
                  {:else}
                    {const field = $derived(fields.get(id.slice(6)))}
                    {#if field}<FieldValue {field} values={x.fields?.[field.id]} />{/if}
                  {/if}
                </td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </Table>
    {/if}
    <BulkBar count={selected.size || (menu ? targets.length : 0)} onclear={() => { selected.clear(); menu = undefined; }}>
      {#if !archived}
        {#snippet status()}{t("Status")}<kbd class="ui-kbd">S</kbd>{/snippet}
        {#snippet assignee()}{t("Assignee")}<kbd class="ui-kbd">A</kbd>{/snippet}
        <Picker bind:open={() => menu === "status", (open) => { menu = open ? "status" : undefined; }} label={t("Set status")} button={status} choices={statusChoices()} onpick={(s) => void set(s.label, { statusId: s.id }, (x) => ({ statusId: x.statusId }))} />
        <Picker bind:open={() => menu === "assignee", (open) => { menu = open ? "assignee" : undefined; }} label={t("Assign to")} button={assignee} search={findPeople} onpick={(who) => void set(who.id ? t("Assigned") : t("Unassigned"), { assigneeId: who.id }, (x) => ({ assigneeId: x.assigneeId }))} />
      {/if}
      {#if selected.size}<Button onclick={() => void archive()}>{archived ? t("Restore") : t("Archive")}</Button>{/if}
    </BulkBar>
  {/if}
</div>
<Peek />
<Keys />

<style>
  .text {
    flex: 1 1 12rem;
    max-width: 20rem;
  }
  .filter {
    max-width: 13rem;
  }
  .task {
    min-width: 18rem;
  }
  .tree {
    display: flex;
    align-items: center;
    gap: 0.35rem;
  }
  .fold {
    flex: none;
    width: 1.75rem;
  }
  .short {
    white-space: nowrap;
  }
  .context {
    color: var(--muted);
  }
</style>
