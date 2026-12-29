<!-- @component A board: its tasks in columns by status, and in rows when the reader wants. What others change is shown as it happens. -->
<script lang="ts">
  import Settings2 from "@lucide/svelte/icons/settings-2";
  import SlidersHorizontal from "@lucide/svelte/icons/sliders-horizontal";
  import { SvelteMap } from "svelte/reactivity";
  import Board from "../tegel/ui/Board.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Menu from "../tegel/ui/Menu.svelte";
  import MenuItem from "../tegel/ui/MenuItem.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { onEvents, t, title, type LiveEvent } from "../workspace";
  import { and, api, leaf, type Patch, type Task } from "./api";
  import BoardCard from "./BoardCard.svelte";
  import BoardSettings from "./BoardSettings.svelte";
  import { catalog } from "./catalog.svelte";
  import Face from "./Face.svelte";
  import { fieldsOf } from "./fields.svelte";
  import Keys from "./Keys.svelte";
  import { nameOf } from "./names.svelte";
  import { peekLink } from "./nav";
  import Peek from "./Peek.svelte";
  import { Prefs } from "./prefs.svelte";
  import { statusShapes } from "./StatusIcon.svelte";
  import TypeIcon from "./TypeIcon.svelte";
  import { tasks } from "./words";

  let { id }: { id: string } = $props();

  type Rows = "" | "parent" | "assignee" | "type";
  const load = new Load(() => api.boardView(id));
  const view = $derived(load.data);
  const board = $derived(view?.board);
  title(() => board?.name);
  // The server's cards, and then with every change that was made or heard of.
  let cards = $derived((view?.columns ?? []).flatMap((c) => c.cards ?? []));
  const columns = $derived(
    (view?.columns ?? []).map((c, i) => {
      const statuses = c.statuses ?? [];
      const name = c.fallback ? statuses.map((s) => catalog.status(s)?.name ?? s).join(", ") : c.name;
      return { id: String(i), name, statuses, fixed: c.fallback, icon: statusShapes[catalog.status(statuses[0] ?? "")?.category ?? "todo"], note: c.fallback ? t("(not on the board)") : undefined };
    }),
  );
  const columnOf = (x: Task) => columns.find((c) => c.statuses.includes(x.statusId))?.id ?? "";

  const prefs = new Prefs<{ cardFields: string[]; rows?: Rows; collapsed: string[] }>(() => `board:${id}`, { cardFields: [], collapsed: [] });
  const rows = $derived<Rows>(prefs.value.rows ?? board?.groupBy ?? "");
  const fields = $derived(fieldsOf(cards.map((x) => x.projectId)));
  const groupOf = (x: Task) => ({ "": "", assignee: x.assigneeId, parent: x.parentId, type: x.typeId })[rows];

  const parentIds = $derived(rows === "parent" ? [...new Set(cards.map((x) => x.parentId).filter(Boolean))].sort().join(",") : "");
  const parents = new Load(async () => (parentIds ? await api.query({ filter: leaf("id", ...parentIds.split(",")), archived: true }) : []));
  const parentOf = (key: string) => parents.data?.find((x) => x.id === key);
  function groupName(key: string) {
    if (rows === "assignee") return key ? nameOf(key) : t("Unassigned");
    if (rows === "type") return catalog.type(key)?.name ?? key;
    const parent = parentOf(key);
    return !key ? t("No parent") : parent ? `${parent.key} ${parent.title}` : "…";
  }
  // Those without one are last.
  const groups = $derived(rows ? [...new Set(cards.map(groupOf))].map((key) => ({ id: key, name: groupName(key) })).sort((a, b) => Number(!a.id) - Number(!b.id) || a.name.localeCompare(b.name)) : undefined);

  /** Puts a task where it is now, first in its column, or takes it from the board. */
  function place(key: string, task?: Task) {
    if (task && !columnOf(task)) void load.reload(); // a status that is new here: the server places it
    else cards = [...(task ? [task] : []), ...cards.filter((x) => x.id !== key)];
  }
  // What others change is lit for a while.
  const lit = new SvelteMap<string, ReturnType<typeof setTimeout>>();
  function light(key: string) {
    clearTimeout(lit.get(key));
    lit.set(key, setTimeout(() => lit.delete(key), 6000));
  }
  async function heard(e: LiveEvent) {
    if (e.topic !== "tasks" || !board) return void load.reload();
    const old = cards.find((x) => x.id === e.id);
    if (old && e.version !== undefined && old.version >= e.version) return; // the reader's own change
    try {
      const [task] = await api.query({ filter: and(board.filter, leaf("id", e.id)) });
      place(e.id, task);
      if (task) light(e.id);
    } catch {
      void load.reload();
    }
  }
  onEvents(() => ["tasks", "statuses", `board:${id}`], (e) => void heard(e), () => void load.reload(), () => view?.seq);

  // A card dropped in a column gets its first status, and in a row that row's assignee, parent or type.
  async function move(task: Task, column: string, group: string) {
    const statuses = columns.find((c) => c.id === column)?.statuses ?? [];
    const patch: Patch = {};
    if (!statuses.includes(task.statusId)) patch.statusId = statuses[0];
    if (rows === "assignee" && group !== task.assigneeId) patch.assigneeId = group;
    if (rows === "parent" && group && group !== task.parentId) patch.parentId = group;
    if (rows === "type" && group !== task.typeId) patch.typeId = group;
    if (!Object.keys(patch).length) return;
    place(task.id, { ...task, ...patch, fields: task.fields, category: catalog.status(patch.statusId ?? "")?.category ?? task.category });
    try {
      place(task.id, await api.update(task.id, patch));
    } catch (e) {
      toast.bad((e as Error).message);
      await load.reload();
    }
  }

  let settings = $state(false);
  const sub = $derived(
    [
      tasks(cards.length),
      board?.doneDays && t("{days, plural, one {done tasks stay for # day} other {done tasks stay for # days}}", { days: board.doneDays }),
      view?.truncated && t("only the first 2,000 are shown"),
    ]
      .filter(Boolean)
      .join(" · "),
  );
  const cardFields = $derived(prefs.value.cardFields);
</script>

{#snippet fieldsButton()}<SlidersHorizontal class="ui-icon" />{t("Card fields")}{/snippet}
{#snippet band(key: string)}
  {#if rows === "assignee"}<Face id={key} />{:else if rows === "type"}<TypeIcon id={key} />{:else}{const parent = $derived(parentOf(key))}{#if parent}<TypeIcon id={parent.typeId} />{/if}{/if}
{/snippet}

<div class="ui-stack" data-full-width>
  <Failure text={load.error} onretry={load.reload} />
  {#if board}
    <PageHead title={board.name} {sub}>
      <Choice label={t("Rows")} value={rows} options={[{ value: "", label: t("No rows") }, { value: "parent", label: t("By parent") }, { value: "assignee", label: t("By assignee") }, ...(rows === "type" ? [{ value: "type" as const, label: t("By type") }] : [])]} onchange={(next) => prefs.change({ rows: next })} />
      <Menu button={fieldsButton} align="end">
        {#each [...fields.values()] as f (f.id)}<MenuItem checked={cardFields.includes(f.id)} hint={catalog.project(f.projectId)?.key} onclick={() => prefs.change({ cardFields: cardFields.includes(f.id) ? cardFields.filter((x) => x !== f.id) : [...cardFields, f.id] })}>{f.name}</MenuItem>
        {:else}<MenuItem disabled>{t("These projects have no custom fields.")}</MenuItem>{/each}
      </Menu>
      <Button onclick={() => { settings = true; }}><Settings2 class="ui-icon" />{t("Board settings")}</Button>
    </PageHead>
    <Board label={board.name} {columns} items={cards} key={(x) => x.id} column={columnOf} href={(x) => peekLink(x.key)} onmove={(x, column, group) => void move(x, column, group)} {groups} group={groupOf} folded={prefs.value.collapsed} onfold={(collapsed) => prefs.change({ collapsed })} {band} lit={(x) => lit.has(x.id)}>
      {#snippet children(task)}<BoardCard {task} fields={cardFields.flatMap((f) => fields.get(f) ?? [])} lit={lit.has(task.id)} />{/snippet}
    </Board>
    {#if settings}<BoardSettings {board} onclose={() => { settings = false; }} onsaved={load.reload} />{/if}
  {:else if !load.error}<p class="ui-muted ui-late">{t("Loading…")}</p>{/if}
</div>
<Peek />
<Keys />
