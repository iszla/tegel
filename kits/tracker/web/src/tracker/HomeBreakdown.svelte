<!-- @component The reader's larger tasks with nothing under them yet. -->
<script lang="ts">
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { t, workspace } from "../workspace";
  import { and, api, leaf } from "./api";
  import { catalog } from "./catalog.svelte";
  import { taskLink } from "./nav";
  import TypeIcon from "./TypeIcon.svelte";

  const load = new Load(async () => {
    const top = Math.min(...catalog.planning.map((x) => x.level));
    const below = catalog.planning.filter((x) => x.level > top).map((x) => x.id);
    if (!below.length) return [];
    const found = await api.query({ filter: and(leaf("type", ...below), leaf("assignee", workspace.me.id), leaf("category", "in_progress", "blocked", "todo")), limit: 200 });
    return found.filter((x) => !x.progress.total && !x.progress.hidden).slice(0, 5);
  });
</script>

{#if load.data?.length}
  <Section title={t("Needs breakdown")} sub={t("Yours, with no tasks yet")}>
    <List label={t("Needs breakdown")}>
      {#each load.data as x (x.id)}<ListItem title={x.title} sub={x.key} href={taskLink(x.key)}>{#snippet before()}<TypeIcon id={x.typeId} />{/snippet}</ListItem>{/each}
    </List>
  </Section>
{/if}
