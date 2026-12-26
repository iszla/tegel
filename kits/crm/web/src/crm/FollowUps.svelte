<!-- @component The page with everything there is to do. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import { onLive, query, setQuery, t, title, workspace } from "../workspace";
  import { api, TOPIC } from "./api";
  import ByDue from "./ByDue.svelte";
  import FollowUpDialog from "./FollowUpDialog.svelte";
  import FollowUpList from "./FollowUpList.svelte";

  title(() => t("Follow-ups"));
  const everyone = $derived(query().has("everyone"));
  const done = $derived(query().has("done"));
  // Kept with what was asked, so that a list isn't shown as another while the next is fetched.
  const load = new Load(async () => {
    const asked = { done, everyone };
    return { ...asked, list: await api.followUps({ person: asked.everyone ? "" : workspace.me.id, done: asked.done }) };
  });
  onLive(TOPIC, () => void load.reload());
  const changed = () => void load.reload();
  let adding = $state(false);
</script>

<div class="ui-stack page">
  <PageHead title={t("Follow-ups")} sub={load.data && !load.data.done ? t("{n, plural, one {# to do} other {# to do}}", { n: load.data.list.length }) : undefined}>
    {#if workspace.can("crm.edit")}<Button variant="primary" onclick={() => { adding = true; }}><Icon name="plus" />{t("New follow-up")}</Button>{/if}
  </PageHead>
  <div class="ui-row">
    <Choice label={t("Whose")} value={everyone ? "all" : "me"} options={[{ value: "me", label: t("Mine") }, { value: "all", label: t("Everyone's") }]} onchange={(v) => setQuery({ everyone: v === "all" ? "1" : "" })} />
    <Choice label={t("Which")} value={done ? "done" : "open"} options={[{ value: "open", label: t("To do") }, { value: "done", label: t("Done") }]} onchange={(v) => setQuery({ done: v === "done" ? "1" : "" })} />
  </div>
  <Failure text={load.error} />
  {#if load.data?.list.length === 0}
    {#if load.data.done}<Empty title={t("Nothing done yet")} />
    {:else}<Empty title={t("Nothing to follow up")}>{t("Add follow-ups to your deals and customers, and you are reminded the same morning.")}</Empty>{/if}
  {:else if load.data?.done}<FollowUpList label={t("Done")} list={load.data.list} who={load.data.everyone} {changed} />
  {:else if load.data}<ByDue list={load.data.list} who={load.data.everyone} {changed} />{/if}
</div>
{#if adding}<FollowUpDialog onclose={() => { adding = false; }} onsaved={changed} />{/if}

<style>
  .page {
    max-width: 52rem;
  }
</style>
