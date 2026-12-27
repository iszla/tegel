<!-- @component What a task is linked to outside the tracker, such as pull requests that an app keeps up to date. -->
<script lang="ts">
  import ExternalLink from "@lucide/svelte/icons/external-link";
  import Button from "../tegel/ui/Button.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { t } from "../workspace";
  import { api, type Task } from "./api";

  let { task, editable }: { task: Task; editable: boolean } = $props();

  // An app's change of a link comes as an event about the task, without a new
  // version: every new `task` fetches them again.
  const load = new Load(() => api.remoteLinks((void task, task.id)));
  const list = $derived(load.data ?? []);
  let adding = $state(false);
  let form = $state({ url: "", title: "" });
  const action = new Action();
  const tones: Record<string, "ok" | "bad" | "warn"> = { good: "ok", bad: "bad", warning: "warn" };
</script>

{#snippet add()}<Button small onclick={() => { form = { url: "", title: "" }; adding = true; }}><Icon name="plus" />{t("Add a web link")}</Button>{/snippet}

{#if editable || list.length}
  <Section title={t("Elsewhere")} level={3} actions={editable ? add : undefined}>
    {#if list.length}
      <List label={t("Elsewhere")}>
        {#each list as l (l.id)}
          <ListItem icon={ExternalLink} sub={l.ownerName || l.owner.replace(/^(user|app):/, "")}>
            {#snippet title()}<a class="ui-link" href={l.url} target="_blank" rel="noopener noreferrer">{l.title}</a>{/snippet}
            {#snippet after()}
              {#if l.status}<Tag text={l.status} tone={tones[l.tone ?? ""]} />{/if}
              {#if editable}<Button small variant="ghost" square aria-label={t("Remove {name}", { name: l.title })} onclick={() => void action.run(async () => { await api.deleteRemoteLink(l.id); await load.reload(); })}><Icon name="x" /></Button>{/if}
            {/snippet}
          </ListItem>
        {/each}
      </List>
    {/if}
    <Failure text={action.error ?? load.error} />
  </Section>
{/if}
<FormDialog bind:open={adding} title={t("Add a web link")} action={t("Add")} onsave={async () => { await api.setRemoteLink(task.id, { url: form.url.trim(), title: form.title.trim() }); await load.reload(); }}>
  <Field label={t("Link URL")}><Input type="url" bind:value={form.url} placeholder={t("https://…")} required autofocus /></Field>
  <Field label={t("Link title")}><Input bind:value={form.title} placeholder={t("Title, such as Design")} required /></Field>
</FormDialog>
