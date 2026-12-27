<!-- @component The tasks under a task, and a line to add one. -->
<script lang="ts">
  import { untrack } from "svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Action } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import { t } from "../workspace";
  import { api, type Task } from "./api";
  import { catalog } from "./catalog.svelte";
  import Face from "./Face.svelte";
  import { taskLink } from "./nav";
  import Progress from "./Progress.svelte";
  import StatusIcon from "./StatusIcon.svelte";
  import TypeIcon from "./TypeIcon.svelte";

  let { task, parts, editable, changed }: { task: Task; parts: Task[]; editable: boolean; changed: () => Promise<unknown> } = $props();

  // By default, a part is of the next level down.
  const level = $derived(catalog.type(task.typeId)?.level ?? 0);
  const allowed = $derived(catalog.types.filter((x) => x.level >= level));
  let type = $state(untrack(() => (allowed.find((x) => x.level > level) ?? allowed[0])?.id ?? ""));
  let title = $state("");
  const adding = new Action();
  const done = $derived(parts.filter((x) => x.category === "done").length);

  async function add(event: SubmitEvent) {
    event.preventDefault();
    if (!title.trim()) return;
    const added = await adding.run(async () => {
      await api.create({ parentId: task.id, typeId: type, title: title.trim() });
      await changed();
    });
    if (added) title = "";
  }
</script>

{#snippet progress()}<Progress {task} />{/snippet}

{#if editable || parts.length || task.progress.hidden}
  <Section title={t("Parts")} level={3} sub={parts.length ? t("{done} of {total} done", { done, total: parts.length }) : undefined} actions={progress}>
    {#if parts.length}
      <List label={t("Parts")}>
        {#each parts as part (part.id)}
          <ListItem title={part.title} sub={part.key} href={taskLink(part.key)} dim={part.category === "done"}>
            {#snippet before()}<span class="marks"><StatusIcon category={part.category} title={catalog.status(part.statusId)?.name} /><TypeIcon id={part.typeId} /></span>{/snippet}
            {#snippet after()}<Progress task={part} /><Face id={part.assigneeId} />{/snippet}
          </ListItem>
        {/each}
      </List>
    {/if}
    {#if task.progress.hidden}<p class="ui-muted">{t("{hidden} more in projects you can't see", { hidden: task.progress.hidden })}</p>{/if}
    {#if editable && allowed.length}
      <form class="ui-row" onsubmit={add}>
        <span class="type"><Select aria-label={t("The part's type")} bind:value={type} options={allowed.map((x) => ({ value: x.id, label: x.name }))} /></span>
        <span class="title"><Input aria-label={t("The part's title")} placeholder={t("Add a part: title, then Enter")} autocomplete="off" maxlength={500} bind:value={title} /></span>
      </form>
      <Failure text={adding.error} />
    {/if}
  </Section>
{/if}

<style>
  .marks {
    display: flex;
    gap: 0.4rem;
  }
  .type {
    flex: 0 1 9rem;
  }
  .title {
    flex: 1 1 10rem;
  }
</style>
