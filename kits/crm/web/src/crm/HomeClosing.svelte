<!-- @component The open deals expected to be decided this month, or earlier. -->
<script lang="ts">
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { format, isoDay, link, onLive, t } from "../workspace";
  import { api, TOPIC } from "./api";
  import StageTag from "./StageTag.svelte";

  const now = new Date();
  const last = isoDay(new Date(now.getFullYear(), now.getMonth() + 1, 0).getDate() - now.getDate());
  const setup = new Load(api.setup);
  const load = new Load(() => api.deals({ status: "open", closesBy: last }, 0, 8));
  onLive(TOPIC, () => void load.reload());
</script>

{#if load.data?.total}
  <Section title={t("Deals closing this month")}>
    {#snippet actions()}<span class="ui-muted">{load.data?.total}</span>{/snippet}
    <List label={t("Deals closing this month")}>
      {#each load.data.deals as d (d.id)}
        <ListItem title={d.name} sub={d.customerName} href={link(`deals?deal=${d.id}`)}>
          {#snippet after()}
            <StageTag deal={d} stages={setup.data?.stages ?? []} />
            <span>{format.money(d.value, d.currency)}</span>
            <span class={d.closes < isoDay() ? "late" : "ui-muted"}>{format.shortDate(d.closes)}</span>
          {/snippet}
        </ListItem>
      {/each}
    </List>
  </Section>
{/if}

<style>
  .late {
    color: var(--bad);
    font-weight: 500;
  }
</style>
