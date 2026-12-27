<!-- @component What the reader has to do: late, today, and a few to come. -->
<script lang="ts">
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { isoDay, link, onLive, t, workspace } from "../workspace";
  import { api, TOPIC } from "./api";
  import ByDue from "./ByDue.svelte";

  const load = new Load(() => api.followUps({ person: workspace.me.id }));
  onLive(TOPIC, () => void load.reload());
  const today = isoDay();
  const shown = $derived([...(load.data ?? []).filter((f) => f.due <= today), ...(load.data ?? []).filter((f) => f.due > today).slice(0, 5)]);
</script>

{#if load.data}
  <Section title={t("My follow-ups")}>
    {#snippet actions()}<a class="ui-link" href={link("followups")}>{t("Show all")}</a>{/snippet}
    {#if shown.length}<ByDue list={shown} who={false} level={3} changed={() => void load.reload()} />
    {:else}<p class="ui-muted">{t("Nothing to follow up.")}</p>{/if}
  </Section>
{/if}
