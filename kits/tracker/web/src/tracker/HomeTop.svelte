<!-- @component How far the largest open work has come. -->
<script lang="ts">
  import { Load } from "../tegel/ui/load.svelte";
  import ProgressBar from "../tegel/ui/ProgressBar.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { format, link, t } from "../workspace";
  import { and, api, leaf } from "./api";
  import { catalog } from "./catalog.svelte";
  import { taskLink } from "./nav";
  import { doneShare } from "./rows";
  import TypeIcon from "./TypeIcon.svelte";

  const load = new Load(async () => {
    const top = Math.min(...catalog.planning.map((x) => x.level));
    const types = catalog.planning.filter((x) => x.level === top).map((x) => x.id);
    return types.length ? await api.query({ filter: and(leaf("type", ...types), leaf("category", "in_progress", "blocked", "todo")), limit: 5 }) : [];
  });
</script>

{#if load.data?.length}
  <Section title={t("The big picture")}>
    {#snippet actions()}<a class="ui-link" href={link("tracker/roadmap")}>{t("Roadmap")}</a>{/snippet}
    <ul>
      {#each load.data as x (x.id)}
        {const share = $derived(Math.round(doneShare(x) * 100) / 100)}
        <li>
          <span class="name"><TypeIcon id={x.typeId} /><a class="ui-link" href={taskLink(x.key)}>{x.title}</a></span>
          <ProgressBar label={x.key} value={share} text={[format.percent(share), x.progress.hidden && t("+{hidden} hidden", { hidden: x.progress.hidden })].filter(Boolean).join(" · ")} />
        </li>
      {/each}
    </ul>
  </Section>
{/if}

<style>
  ul {
    display: grid;
    gap: 1rem;
    list-style: none;
  }
  .name {
    display: flex;
    gap: 0.5rem;
  }
  li {
    display: grid;
    gap: 0.35rem;
  }
</style>
