<!-- @component The tasks that a task is linked to. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import { t } from "../workspace";
  import { api, leaf, type LinkKind, type Task } from "./api";
  import { taskLink } from "./nav";
  import StatusIcon from "./StatusIcon.svelte";
  import { linkName, links } from "./words";

  let { task, editable }: { task: Task; editable: boolean } = $props();

  const load = new Load(async () => {
    void task.version;
    const { links, hidden } = await api.links(task.id);
    const ids = (links ?? []).map((l) => l.taskId);
    const found = ids.length ? await api.query({ filter: leaf("id", ...ids), archived: true }) : [];
    const list = (links ?? []).flatMap(({ kind, taskId }) => found.filter((x) => x.id === taskId).map((other) => ({ kind, other })));
    return { list, hidden };
  });
  const list = $derived(load.data?.list ?? []);
  const hidden = $derived(load.data?.hidden ?? 0);
  let kind = $state<LinkKind>("blocks");
  let key = $state("");
  const action = new Action();

  const change = (what: () => Promise<unknown>) => action.run(async () => { await what(); await load.reload(); });
  async function add(event: SubmitEvent) {
    event.preventDefault();
    if (key.trim() && (await change(() => api.link(task.id, kind, key.trim())))) key = "";
  }
</script>

{#if editable || list.length || hidden}
  <Section title={t("Links")} level={3} sub={hidden ? t("{hidden, plural, one {# more is to a task you can't see} other {# more are to tasks you can't see}}", { hidden }) : undefined}>
    {#if list.length}
      <List label={t("Links")}>
        {#each list as { kind, other } (kind + other.id)}
          <ListItem title={other.title} sub={[linkName(kind), other.key]} href={taskLink(other.key)}>
            {#snippet before()}<StatusIcon category={other.category} />{/snippet}
            {#snippet after()}{#if editable}<Button small variant="ghost" square aria-label={t("Remove link to {key}", { key: other.key })} onclick={() => void change(() => api.unlink(task.id, kind, other.id))}><Icon name="x" /></Button>{/if}{/snippet}
          </ListItem>
        {/each}
      </List>
    {/if}
    {#if editable}
      <form class="ui-row" onsubmit={add}>
        <span class="kind"><Select aria-label={t("Link kind")} bind:value={kind} options={links.map((l) => ({ value: l.id, label: t(l.name) }))} /></span>
        <span class="key"><Input aria-label={t("Other task")} placeholder={t("Key, such as BE-12, then Enter")} autocomplete="off" bind:value={key} /></span>
      </form>
    {/if}
    <Failure text={action.error ?? load.error} />
  </Section>
{/if}

<style>
  .kind {
    flex: 0 1 11rem;
  }
  .key {
    flex: 1 1 10rem;
  }
</style>
