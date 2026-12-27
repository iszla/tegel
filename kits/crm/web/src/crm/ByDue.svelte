<!-- @component Follow-ups in groups: the late ones, today's and the rest. -->
<script lang="ts">
  import Section from "../tegel/ui/Section.svelte";
  import { daysFromNow, msg, t } from "../workspace";
  import type { FollowUp } from "./api";
  import FollowUpList from "./FollowUpList.svelte";

  let { list, who, level = 2, changed }: { list: FollowUp[]; who: boolean; level?: 2 | 3; changed: () => void } = $props();

  const parts = $derived([
    { title: t(msg("Late", "several follow-ups")), list: list.filter((f) => daysFromNow(f.due) < 0) },
    { title: t("Today"), list: list.filter((f) => daysFromNow(f.due) === 0) },
    { title: t("Coming up"), list: list.filter((f) => daysFromNow(f.due) > 0) },
  ]);
</script>

{#each parts as part, i (i)}
  {#if part.list.length}
    <Section title={part.title} {level}>
      {#snippet actions()}<span class="ui-muted">{part.list.length}</span>{/snippet}
      <FollowUpList label={part.title} list={part.list} {who} {changed} />
    </Section>
  {/if}
{/each}
