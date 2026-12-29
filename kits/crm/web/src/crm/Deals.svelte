<!-- @component The board, or the list, and the deal in the address (?deal=) in a panel beside it. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import { msg, query, setQuery, t, title, workspace } from "../workspace";
  import DealBoard from "./DealBoard.svelte";
  import DealDialog from "./DealDialog.svelte";
  import DealList from "./DealList.svelte";
  import DealPanel from "./DealPanel.svelte";

  title(() => t("Deals"));
  const mine = $derived(query().has("mine"));
  const list = $derived(query().has("list"));
  const open = $derived(query().get("deal"));
  const owner = $derived(mine ? workspace.me.id : "");
  let adding = $state(false);
  const add = () => { adding = true; };
</script>

<div class="ui-stack" data-full-width={!list || undefined}>
  <PageHead title={t("Deals")}>
    <Choice label={t("Whose")} value={mine ? "me" : ""} options={[{ value: "", label: t("Everyone's") }, { value: "me", label: t("Mine") }]} onchange={(v) => setQuery({ mine: v && "1", from: "" })} />
    <Choice label={t("Show as")} value={list ? "list" : ""} options={[{ value: "", label: t(msg("Board", "open deals")) }, { value: "list", label: t("List") }]} onchange={(v) => setQuery({ list: v && "1", from: "", status: "" })} />
    {#if workspace.can("crm.edit")}<Button variant="primary" onclick={add}><Icon name="plus" />{t("New deal")}</Button>{/if}
  </PageHead>
  {#if list}<DealList {owner} />{:else}<DealBoard {owner} onadd={add} />{/if}
</div>
{#if open}<DealPanel id={open} onclose={() => setQuery({ deal: "" })} />{/if}
{#if adding}<DealDialog onclose={() => { adding = false; }} />{/if}
