<!-- @component The CRM's part of a customer's page. -->
<script lang="ts">
  import type { Customer } from "../customers";
  import Button from "../tegel/ui/Button.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { format, link, onLive, t, workspace } from "../workspace";
  import { api, TOPIC } from "./api";
  import DealDialog from "./DealDialog.svelte";
  import FollowUpDialog from "./FollowUpDialog.svelte";
  import FollowUpList from "./FollowUpList.svelte";
  import Next from "./Next.svelte";
  import StageTag from "./StageTag.svelte";

  let { customer }: { customer: Customer } = $props();

  const setup = new Load(api.setup);
  const followUps = new Load(() => api.followUps({ customer: customer.id }));
  const deals = new Load(() => api.deals({ customer: customer.id }, 0, 100));
  function reload() {
    void followUps.reload();
    void deals.reload();
  }
  onLive(TOPIC, reload);
  // The open ones first.
  const sorted = $derived([...(deals.data?.deals ?? [])].sort((a, b) => Number(b.status === "open") - Number(a.status === "open")));
  const edit = $derived(workspace.can("crm.edit"));
  let adding = $state<"deal" | "follow">();
  const close = () => { adding = undefined; };
</script>

{#snippet follow()}<Button small onclick={() => { adding = "follow"; }}><Icon name="plus" />{t("Add")}</Button>{/snippet}
{#snippet deal()}<Button small onclick={() => { adding = "deal"; }}><Icon name="plus" />{t("Add")}</Button>{/snippet}

<Section title={t("Follow-ups")} actions={edit ? follow : undefined}>
  {#if followUps.data?.length}<FollowUpList label={t("Follow-ups")} list={followUps.data} where={false} changed={reload} />
  {:else if followUps.data}<p class="ui-muted">{t("Nothing planned.")}</p>{/if}
</Section>
<Section title={t("Deals")} actions={edit ? deal : undefined}>
  {#if sorted.length}
    <List label={t("Deals")}>
      {#each sorted as d (d.id)}
        <ListItem title={d.name} href={link(`deals?deal=${d.id}`)}>
          {#if d.status === "open"}<Next next={d.next} more={d.more} />{/if}
          {#snippet after()}<span>{format.money(d.value, d.currency)}</span><StageTag deal={d} stages={setup.data?.stages ?? []} />{/snippet}
        </ListItem>
      {/each}
    </List>
  {:else if deals.data}<p class="ui-muted">{t("No deals yet.")}</p>{/if}
</Section>
{#if adding === "deal"}<DealDialog {customer} onclose={close} onsaved={reload} />{/if}
{#if adding === "follow"}<FollowUpDialog {customer} onclose={close} onsaved={reload} />{/if}
