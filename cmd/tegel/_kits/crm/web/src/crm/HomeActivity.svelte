<!-- @component The latest from all customers. -->
<script lang="ts">
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Timeline from "../tegel/ui/Timeline.svelte";
  import { onLive, People, t } from "../workspace";
  import { api, TOPIC } from "./api";
  import HistoryItem from "./HistoryItem.svelte";

  const people = new People();
  const load = new Load(() => api.entries({ limit: 10 }));
  onLive(TOPIC, () => void load.reload());
</script>

{#if load.data?.entries.length}
  <Section title={t("Recent activity")}>
    <Timeline label={t("Recent activity")}>
      {#each load.data.entries as entry (entry.id)}<HistoryItem {entry} who={people.name(entry.author)} customers />{/each}
    </Timeline>
  </Section>
{/if}
