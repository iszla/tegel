<!-- @component The tracker's part of the menu: the projects with their board and views, and the other saved views. -->
<script lang="ts">
  import Bookmark from "@lucide/svelte/icons/bookmark";
  import Timer from "@lucide/svelte/icons/timer";
  import Users from "@lucide/svelte/icons/users";
  import Button from "../tegel/ui/Button.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import { link, path, t, workspace } from "../workspace";
  import { api, type SavedView } from "./api";
  import { attempt } from "./attempt";
  import { catalog } from "./catalog.svelte";
  import { views } from "./lists.svelte";
  import { boardLink, filters, listLink } from "./nav";
  import ProjectMark from "./ProjectMark.svelte";

  const may = $derived(workspace.can("tracker.task.view"));
  const boards = new Load(async () => (may && catalog.projects.length ? await api.boards() : []));
  const saved = $derived(may && catalog.projects.length ? views.list : []);
  const others = $derived(saved.filter((v) => v.scope !== "project"));

  const viewLink = (v: SavedView) => listLink(Object.fromEntries(new URLSearchParams(v.query)));
  const here = $derived(link(`${path()}${filters().size ? `?${filters()}` : ""}`));
  const current = (address: string) => (address === here ? ("page" as const) : undefined);

  async function remove(v: SavedView) {
    const title = v.scope === "tenant" ? t("Delete the view “{name}” for everyone?", { name: v.name }) : t("Delete the view “{name}”?", { name: v.name });
    if (!(await confirm({ title, action: t("Delete"), danger: true }))) return;
    await attempt(() => api.deleteView(v.id));
    await views.reload();
  }
</script>

{#snippet item(address: string, name: string)}<a class="under" href={address} aria-current={current(address)}><span class="name">{name}</span></a>{/snippet}

{#if may && catalog.projects.length}
  <nav class="ui-nav" aria-label={t("Projects")}>
    {#if catalog.projects.some((p) => p.worklogs)}<a href={link("tracker/week")} aria-current={current(link("tracker/week"))}><Timer class="ui-icon" />{t("My week")}</a>{/if}
    <div class="ui-nav-head">{t("Projects")}</div>
    {#each catalog.projects as p (p.id)}
      {const board = $derived(boards.data?.find((b) => b.projectId === p.id))}
      <a href={listLink({ project: p.id })} aria-current={current(listLink({ project: p.id }))}><ProjectMark id={p.id} /><span class="name">{p.name}</span></a>
      {#if board}{@render item(boardLink(board.id), t("Board"))}{/if}
      {#each saved.filter((v) => v.scope === "project" && v.projectId === p.id) as v (v.id)}{@render item(viewLink(v), v.name)}{/each}
    {/each}
    {#if others.length}
      <div class="ui-nav-head">{t("Saved views")}</div>
      {#each others as v (v.id)}
        <div class="view">
          <a href={viewLink(v)} aria-current={current(viewLink(v))} title={v.scope === "tenant" ? t("Shared with everyone") : t("Only you")}>{#if v.scope === "tenant"}<Users class="ui-icon" />{:else}<Bookmark class="ui-icon" />{/if}<span class="name">{v.name}</span></a>
          {#if v.owner === workspace.me.id || catalog.admin}<Button small square variant="ghost" aria-label={t("Delete the view {name}", { name: v.name })} onclick={() => void remove(v)}><Icon name="x" /></Button>{/if}
        </div>
      {/each}
    {/if}
  </nav>
{/if}

<style>
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .under {
    margin-inline-start: 2rem;
    font-size: var(--ui-small);
  }
  .view {
    display: flex;
    align-items: center;
  }
  .view a {
    flex: 1;
    min-width: 0;
  }
</style>
