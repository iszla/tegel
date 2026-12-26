<!-- @component Open tasks without a period, to plan. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import SearchInput from "../tegel/ui/SearchInput.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { t } from "../workspace";
  import { and, api, leaf, type Period, type Task } from "./api";
  import { peekLink } from "./nav";
  import TaskName from "./TaskName.svelte";
  import { num } from "./words";

  let { period, version, onadd, ondrag }: { period: Period; /** Changes with what is planned. */ version: number; onadd: (task: Task) => void; /** The task that is dragged, and nothing when it is let go. */ ondrag: (task?: Task) => void } = $props();

  const MOST = 200;
  let text = $state("");
  const load = new Load(() => {
    void version;
    const words = text.trim();
    return api.query({ filter: and(leaf("period", ""), leaf("category", "todo", "in_progress", "blocked"), ...(words ? [leaf("text", words)] : [])), limit: MOST });
  });
  const list = $derived(load.data ?? []);
</script>

<Section title={t("Backlog")} sub={!load.data ? undefined : list.length === MOST ? t("more than 200 open with no period") : t("{n, plural, one {# open with no period} other {# open with no period}}", { n: list.length })}>
  <SearchInput label={t("Filter the backlog")} placeholder={t("Filter the backlog")} onsearch={(next) => { text = next; }} />
  <ul>
    {#each list as task (task.id)}
      <li draggable="true" ondragstart={(event) => { event.dataTransfer?.setData("text/plain", task.key); ondrag(task); }} ondragend={() => ondrag()}>
        <span class="name"><TaskName {task} href={peekLink(task.key)} /></span>
        {#if task.size || task.estimate > 0}<span class="ui-muted">{task.size || num(task.estimate)}</span>{/if}
        <Button small square variant="ghost" aria-label={t("Add {key} to {period}", { key: task.key, period: period.name })} onclick={() => onadd(task)}><Icon name="plus" /></Button>
      </li>
    {/each}
  </ul>
  <Failure text={load.error} />
</Section>

<style>
  ul {
    max-height: 70vh;
    overflow-y: auto;
    list-style: none;
  }
  li {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding-block: 0.35rem;
    border-bottom: 1px solid var(--line);
    cursor: grab;
  }
  .name {
    flex: 1;
    min-width: 0;
  }
</style>
