<!-- @component The first page, made of the areas' parts. -->
<script lang="ts">
  import Aside from "../tegel/ui/Aside.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import { title, workspace } from "./current.svelte";
  import { format } from "./format";
  import { t } from "./language.svelte";

  title(() => t("Home"));
  const parts = $derived(workspace.areas.flatMap((area) => area.home ?? []).filter((part) => workspace.can(part.perm)));
  const name = $derived(workspace.me.name.split(" ")[0]);
  const hour = new Date().getHours();
  const greeting = $derived(
    !name ? t("Hello") : hour < 5 || hour >= 18 ? t("Good evening, {name}", { name }) : hour < 10 ? t("Good morning, {name}", { name }) : hour < 13 ? t("Hello, {name}", { name }) : t("Good afternoon, {name}", { name }),
  );
  const today = $derived(format.weekday(new Date()));
</script>

{#snippet at(place: string)}
  {#each parts.filter((part) => part.place === place) as { Part }, i (i)}<Part />{/each}
{/snippet}

<div class="ui-stack">
  <PageHead title={greeting} sub={today[0].toUpperCase() + today.slice(1)} />
  {#if parts.length === 0}
    <Empty title={t("Nothing to show yet")}>{t("Your company's customers, deals and other work show up here.")}</Empty>
  {/if}
  {@render at("top")}
  {#if parts.some((part) => part.place === "side")}
    <Aside>
      {@render at("main")}
      {#snippet side()}{@render at("side")}{/snippet}
    </Aside>
  {:else}{@render at("main")}{/if}
</div>
