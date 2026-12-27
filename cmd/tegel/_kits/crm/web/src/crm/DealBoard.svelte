<!-- @component The open deals, in the columns of their stages. -->
<script lang="ts">
  import ThumbsDown from "@lucide/svelte/icons/thumbs-down";
  import Trophy from "@lucide/svelte/icons/trophy";
  import Avatar from "../tegel/ui/Avatar.svelte";
  import Board from "../tegel/ui/Board.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { daysFromNow, format, onLive, People, t, workspace } from "../workspace";
  import { api, TOPIC, type Deal } from "./api";
  import LostDialog from "./LostDialog.svelte";
  import Next from "./Next.svelte";
  import { dealLink } from "./open";

  let { owner, onadd }: { owner: string; onadd: () => void } = $props();

  const load = new Load(() => api.board(owner));
  onLive(TOPIC, () => void load.reload());
  // The server's board, until a card is dropped: then with that card where it is now.
  let board = $derived(load.data);
  const people = new People();
  const edit = $derived(workspace.can("crm.edit"));
  let losing = $state.raw<Deal>();

  function total(stage: string) {
    const by = new Map<string, number>();
    for (const d of board?.deals ?? []) if (d.stage === stage) by.set(d.currency, (by.get(d.currency) ?? 0) + d.value);
    return [...by].map(([currency, value]) => format.money(value, currency, true)).join(" + ");
  }
  const thisMonth = (n: number) => t("{n, plural, one {# this month} other {# this month}}", { n });

  async function reopen(d: Deal) {
    try {
      await api.move(d.id, { status: "open", stage: d.stage });
    } catch (e) {
      toast.bad((e as Error).message);
    }
    await load.reload();
  }
  async function move(d: Deal, to: string) {
    if (to === "lost") {
      losing = d;
      return;
    }
    const won = to === "won";
    if (board) board = { ...board, deals: won ? board.deals.filter((x) => x.id !== d.id) : board.deals.map((x) => (x.id === d.id ? { ...x, stage: to } : x)) };
    try {
      await api.move(d.id, won ? { status: "won", stage: d.stage } : { status: "open", stage: to });
      if (won) toast.ok(t("Won: {name}", { name: d.name }), { label: t("Undo"), run: () => void reopen(d) });
    } catch (e) {
      toast.bad((e as Error).message);
    }
    await load.reload();
  }
</script>

{#snippet add()}<Button variant="primary" onclick={onadd}><Icon name="plus" />{t("New deal")}</Button>{/snippet}

<Failure text={load.error} />
{#if board?.deals.length === 0}
  <Empty title={owner ? t("You have no open deals") : t("No open deals")} actions={edit ? add : undefined} />
{:else if board}
  <Board
    label={t("Open deals by stage")}
    columns={board.stages.map((s) => ({ id: s.id, name: s.name, note: total(s.id) }))}
    items={board.deals}
    key={(d) => d.id}
    column={(d) => d.stage}
    href={(d) => dealLink(d.id)}
    onmove={edit ? (d, to) => void move(d, to) : undefined}
    zones={[
      { id: "won", name: t("Won"), icon: Trophy, tone: "ok", note: thisMonth(board.won) },
      { id: "lost", name: t("Lost"), icon: ThumbsDown, tone: "bad", note: thisMonth(board.lost) },
    ]}
  >
    {#snippet children(d)}
      <b>{d.name}</b>
      <span class="ui-muted small">{d.customerName}</span>
      <span class="foot">
        <span>{format.money(d.value, d.currency)}</span>
        {#if d.closes}<span class={["small", daysFromNow(d.closes) < 0 ? "late" : "ui-muted"]}>{format.shortDate(d.closes)}</span>{/if}
        <Avatar id={d.owner} name={people.name(d.owner)} size="sm" alone />
      </span>
      <span class="next"><Next next={d.next} more={d.more} /></span>
    {/snippet}
  </Board>
{/if}
{#if losing}<LostDialog deal={losing} onclose={() => { losing = undefined; }} onlost={() => void load.reload()} />{/if}

<style>
  .small {
    font-size: var(--ui-small);
  }
  .late {
    color: var(--bad);
    font-weight: 500;
  }
  .foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0 0.5rem;
    margin-top: 0.4rem;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .foot > :global(:last-child) {
    margin-inline-start: auto;
  }
  .next {
    margin-top: 0.5rem;
    padding-top: 0.5rem;
    border-top: 1px solid var(--line);
  }
</style>
