<!-- @component Everything about a deal, and what can be done with it. -->
<script lang="ts">
  import Pencil from "@lucide/svelte/icons/pencil";
  import ThumbsDown from "@lucide/svelte/icons/thumbs-down";
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Trophy from "@lucide/svelte/icons/trophy";
  import Avatar from "../tegel/ui/Avatar.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Fact from "../tegel/ui/Fact.svelte";
  import Facts from "../tegel/ui/Facts.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Menu from "../tegel/ui/Menu.svelte";
  import MenuItem from "../tegel/ui/MenuItem.svelte";
  import Notice from "../tegel/ui/Notice.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { format, onLive, People, t, workspace } from "../workspace";
  import { api, TOPIC, type Deal } from "./api";
  import DealDialog from "./DealDialog.svelte";
  import FollowUpDialog from "./FollowUpDialog.svelte";
  import FollowUpList from "./FollowUpList.svelte";
  import History from "./History.svelte";
  import LostDialog from "./LostDialog.svelte";
  import { reason } from "./words";

  let { deal: d, changed, ondeleted }: { deal: Deal; changed: () => Promise<void>; ondeleted: () => void } = $props();

  const people = new People();
  const setup = new Load(api.setup);
  const followUps = new Load(() => api.followUps({ deal: d.id }));
  onLive(TOPIC, () => void followUps.reload());
  const stages = $derived(setup.data?.stages ?? []);
  const at = $derived(stages.findIndex((s) => s.id === d.stage));
  const edit = $derived(workspace.can("crm.edit"));
  let open = $state<"edit" | "lost" | "follow">();
  const close = () => { open = undefined; };

  async function attempt(what: () => Promise<unknown>) {
    try {
      await what();
      return true;
    } catch (e) {
      toast.bad((e as Error).message);
      return false;
    }
  }
  const move = (status: "open" | "won", stage = d.stage) => attempt(() => api.move(d.id, { status, stage }).then(changed));
  async function remove() {
    const text = t("The deal is gone for good. Its follow-ups and timeline stay with the customer. If you didn't get it, mark it as lost instead.");
    if (!(await confirm({ title: t("Delete {name}?", { name: d.name }), text, action: t("Delete"), danger: true }))) return;
    if (!(await attempt(() => api.deleteDeal(d.id)))) return;
    toast.ok(t("Deleted"));
    ondeleted();
  }
</script>

{#snippet dots()}<Icon name="more" />{/snippet}
{#snippet follow()}<Button small onclick={() => { open = "follow"; }}><Icon name="plus" />{t("Add")}</Button>{/snippet}

<h2>{d.name}</h2>
<div class="stages" role="group" aria-label={t("Stage")}>
  {#each stages as s, i (s.id)}
    <button type="button" class={{ past: d.status === "open" && i < at }} aria-pressed={d.status === "open" && i === at} disabled={!edit} onclick={() => void move("open", s.id)}>{s.name}</button>
  {/each}
</div>
{#if d.status !== "open"}
  {const date = $derived(d.closed ? format.date(d.closed) : "")}
  <Notice tone={d.status === "won" ? "ok" : "bad"}>
    {d.status === "won" ? t("Won {date}", { date }) : t("Lost {date}: {why}", { date, why: reason(d.reason) })}
    {#if edit && stages.length}<div><Button small onclick={() => void move("open", at < 0 ? stages[0].id : d.stage)}>{t("Open again")}</Button></div>{/if}
  </Notice>
{/if}
{#if edit}
  <div class="ui-row">
    {#if d.status === "open"}
      <Button onclick={() => void move("won")}><Trophy class="ui-icon" />{t("Mark as won")}</Button>
      <Button onclick={() => { open = "lost"; }}><ThumbsDown class="ui-icon" />{t("Mark as lost")}</Button>
    {/if}
    <Button onclick={() => { open = "edit"; }}><Pencil class="ui-icon" />{t("Change")}</Button>
    <Menu button={dots} label={t("More")} variant="ghost" square align="end"><MenuItem icon={Trash2} danger onclick={() => void remove()}>{t("Delete")}</MenuItem></Menu>
  </div>
{/if}
<Facts>
  <Fact label={t("Value")}>{format.money(d.value, d.currency)}</Fact>
  {#if d.closes}<Fact label={t("Expected close")}>{format.date(d.closes)}</Fact>{/if}
  <Fact label={t("Responsible")}><span class="ui-row"><Avatar id={d.owner} name={people.name(d.owner)} size="sm" />{people.name(d.owner)}</span></Fact>
  <Fact label={t("Added")}>{format.date(d.created)}</Fact>
</Facts>
<Section title={t("Follow-ups")} level={3} actions={edit ? follow : undefined}>
  {#if followUps.data?.length}<FollowUpList label={t("Follow-ups")} list={followUps.data} where={false} deals={false} changed={() => { void followUps.reload(); void changed(); }} />
  {:else if followUps.data}<p class="ui-muted">{t("Nothing planned.")}</p>{/if}
</Section>
<Section title={t("Timeline")} level={3}><History customer={d.customer} deal={d.id} /></Section>

{#if open === "edit"}<DealDialog deal={d} onclose={close} onsaved={() => void changed()} />{/if}
{#if open === "lost"}<LostDialog deal={d} onclose={close} onlost={() => void changed()} />{/if}
{#if open === "follow"}<FollowUpDialog deal={d.id} onclose={close} onsaved={() => { void followUps.reload(); void changed(); }} />{/if}

<style>
  h2 {
    font-size: 1.25rem;
    overflow-wrap: anywhere;
  }
  .stages {
    display: flex;
    flex-wrap: wrap;
    gap: 3px;
  }
  .stages button {
    flex: 1 1 auto;
    min-height: 2.25rem;
    padding: 0.25rem 0.6rem;
    border: 0;
    border-radius: var(--radius-sm);
    background: var(--surface-2);
    color: var(--ink-2);
    font-size: var(--ui-small);
    font-weight: 500;
    line-height: 1.2;
  }
  .stages button:enabled {
    cursor: pointer;
  }
  .stages button:enabled:hover {
    box-shadow: inset 0 0 0 1px var(--line-strong);
  }
  .stages .past {
    background: var(--accent-soft);
    color: var(--accent-text);
  }
  .stages [aria-pressed="true"] {
    background: var(--accent);
    color: var(--accent-ink);
  }
</style>
