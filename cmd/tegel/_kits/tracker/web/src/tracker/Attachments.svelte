<!-- @component A task's files. Pictures are shown, and other files are downloaded. -->
<script lang="ts">
  import File from "@lucide/svelte/icons/file";
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Button from "../tegel/ui/Button.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import FileDrop from "../tegel/ui/FileDrop.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { format, t, workspace } from "../workspace";
  import { api, type Attachment } from "./api";
  import { nameOf } from "./names.svelte";

  let { task, editable, version }: { task: string; editable: boolean; /** Changes with the task's history. */ version: number } = $props();

  const load = new Load(() => api.attachments((void version, task)));
  const list = $derived(load.data ?? []);
  const action = new Action();
  const change = (what: () => Promise<unknown>) => action.run(async () => { await what(); await load.reload(); });
  const picture = (f: Attachment) => f.contentType.startsWith("image/") && f.contentType !== "image/svg+xml";

  async function remove(f: Attachment) {
    if (await confirm({ title: t("Delete {name}?", { name: f.name }), action: t("Delete"), danger: true })) await change(() => api.deleteAttachment(f.id));
  }
</script>

{#if editable || list.length}
  <Section title={t("Attachments")} level={3}>
    {#if list.length}
      <List label={t("Attachments")}>
        {#each list as f (f.id)}
          <ListItem sub={[nameOf(f.author), format.size(f.size)]}>
            {#snippet before()}{#if picture(f)}<img src={f.url} alt="" loading="lazy" />{:else}<File class="ui-icon" aria-hidden="true" />{/if}{/snippet}
            {#snippet title()}<a class="ui-link" href={f.url} target={picture(f) ? "_blank" : undefined} rel="noreferrer" download={picture(f) ? undefined : f.name}>{f.name}</a>{/snippet}
            {#snippet after()}{#if editable && f.author === workspace.me.id}<Button small variant="ghost" square aria-label={t("Delete {name}", { name: f.name })} onclick={() => void remove(f)}><Trash2 class="ui-icon" /></Button>{/if}{/snippet}
          </ListItem>
        {/each}
      </List>
    {/if}
    {#if editable}<FileDrop multiple max={25 * 1024 * 1024} busy={action.busy} onfiles={(files) => void change(() => api.upload(task, files))} />{/if}
    <Failure text={action.error ?? load.error} />
  </Section>
{/if}

<style>
  img {
    width: 2.5rem;
    height: 2.5rem;
    border-radius: var(--radius-sm);
    object-fit: cover;
  }
</style>
