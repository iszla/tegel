<!-- @component Everything about a task: on its own page, or with `panel` beside a list or a board. -->
<script lang="ts">
  import Archive from "@lucide/svelte/icons/archive";
  import ArchiveRestore from "@lucide/svelte/icons/archive-restore";
  import Pencil from "@lucide/svelte/icons/pencil";
  import Aside from "../tegel/ui/Aside.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Menu from "../tegel/ui/Menu.svelte";
  import MenuItem from "../tegel/ui/MenuItem.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { go, link, onEvents, t } from "../workspace";
  import Activity from "./Activity.svelte";
  import { api, leaf, type Patch, type Task } from "./api";
  import { attempt } from "./attempt";
  import Attachments from "./Attachments.svelte";
  import Description from "./Description.svelte";
  import { taskLink } from "./nav";
  import Parts from "./Parts.svelte";
  import RemoteLinks from "./RemoteLinks.svelte";
  import TaskFacts from "./TaskFacts.svelte";
  import TaskLinks from "./TaskLinks.svelte";
  import TypeIcon from "./TypeIcon.svelte";
  import { blockedBy } from "./words";

  let { key, panel = false }: { key: string; panel?: boolean } = $props();

  /** What a task belongs to, the topmost first, as far as the reader may see it. */
  async function ancestors(task: Task) {
    const all: Task[] = [];
    for (let id = task.parentId; id && all.length < 8; id = all[0].parentId) {
      const up = await api.task(id).catch(() => undefined);
      if (!up) break;
      all.unshift(up);
    }
    return all;
  }
  const load = new Load(async () => {
    const task = await api.task(key);
    const [parts, history, above, comments, { watchers }] = await Promise.all([
      api.query({ filter: leaf("parent", task.id), archived: task.archived }),
      api.history(task.id),
      ancestors(task),
      api.comments(task.id),
      api.watchers(task.id),
    ]);
    parts.sort((a, b) => a.created.localeCompare(b.created));
    return { task, parts, history, above, comments, watchers: watchers ?? [] };
  });
  const task = $derived(load.data?.task);
  const id = $derived(task?.id);
  const editable = $derived(!!task && !task.archived);
  onEvents(() => (id ? [`task:${id}`, `comments:${id}`] : []), () => void load.reload(), () => void load.reload());
  // A project's key was changed: the old one still leads here.
  $effect(() => {
    if (task && !panel && task.key !== key) go(`tracker/tasks/${task.key}`, { replace: true });
  });

  async function run(what: () => Promise<unknown>) {
    await attempt(what);
    await load.reload();
  }
  const change = (patch: Patch) => run(() => api.update(task!.id, patch));

  let title = $state<string>();
  function rename() {
    const next = title?.trim();
    title = undefined;
    if (next && next !== task?.title) void change({ title: next });
  }
  async function archive() {
    if (!task) return;
    const [from, to] = [task.id, !task.archived];
    if (to && load.data?.parts.length && !(await confirm({ title: t("Archive {key} and everything under it?", { key: task.key }), action: t("Archive") }))) return;
    await run(() => api.archive(from, to));
    if (to && !panel && load.data?.task.archived) go("tracker/tasks");
  }
</script>

{#if !task && /not found/i.test(load.error ?? "")}
  <Empty icon="search" title={t("{key} doesn't exist", { key })}>
    {t("The key may be wrong, or you aren't allowed to see the task.")}
    {#snippet actions()}<Button variant="primary" href={link("")}>{t("Go home")}</Button>{/snippet}
  </Empty>
{:else if !task || !load.data}
  <Failure text={load.error} />
  {#if !load.error}<p class="ui-muted ui-late">{t("Loading…")}</p>{/if}
{:else}
  {const { parts, history, above, comments, watchers } = $derived(load.data)}
  <header>
    <nav class="above" aria-label={t("Belongs to")}>
      {#each above as up (up.id)}<span class="up"><TypeIcon id={up.typeId} /><a href={taskLink(up.key)}>{up.key} {up.title}</a><Icon name="right" /></span>{/each}
      <span class="up"><TypeIcon id={task.typeId} /><span class="key">{task.key}</span></span>
      {#if task.archived}<Tag text={t("archived")} />{/if}
      {#if task.blockers > 0}<Tag tone="bad" text={blockedBy(task.blockers)} />{/if}
    </nav>
    <div class="head">
      {#if title === undefined}<svelte:element this={panel ? "h2" : "h1"} class="name">{task.title}</svelte:element>
      {:else}<Input aria-label={t("Title")} autofocus maxlength={500} bind:value={title} onblur={rename} onkeydown={(event) => { if (event.key === "Enter") rename(); else if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); title = undefined; } }} />{/if}
      <Menu label={t("More")} variant="ghost" square align="end">
        {#snippet button()}<Icon name="more" />{/snippet}
        {#if editable}<MenuItem icon={Pencil} onclick={() => { title = task.title; }}>{t("Change the title")}</MenuItem>{/if}
        <MenuItem icon={task.archived ? ArchiveRestore : Archive} onclick={() => void archive()}>{task.archived ? t("Restore") : t("Archive")}</MenuItem>
      </Menu>
    </div>
  </header>
  <Failure text={load.error} />

  {#snippet main()}
    <Description {task} {editable} onsave={async (description) => { await api.update(task.id, { description }); await load.reload(); }} />
    <Parts {task} {parts} {editable} changed={load.reload} />
    <TaskLinks {task} {editable} />
    <RemoteLinks {task} {editable} />
    <Attachments task={task.id} {editable} version={history.length} />
    <Activity {task} {comments} {history} {editable} changed={load.reload} {run} />
  {/snippet}
  {#snippet facts()}<TaskFacts {task} parent={above.at(-1)} {watchers} short={panel} {change} {run} />{/snippet}

  {#if panel}
    {@render facts()}
    <div><a class="ui-link" href={taskLink(task.key)}>{t("All properties on the full page")}</a></div>
    {@render main()}
  {:else}
    <Aside line side={facts}>{@render main()}</Aside>
  {/if}
{/if}

<style>
  header {
    display: grid;
    gap: 0.35rem;
  }
  .above {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.25rem 0.6rem;
    color: var(--muted);
    font-size: var(--ui-small);
  }
  .up {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }
  .up a {
    color: inherit;
    text-decoration: none;
  }
  .up a:hover {
    text-decoration: underline;
  }
  .key {
    font-family: var(--font-mono);
  }
  .head {
    display: flex;
    align-items: start;
    justify-content: space-between;
    gap: 0.5rem;
  }
  .name {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  h2.name {
    font-size: 1.25rem;
  }
</style>
