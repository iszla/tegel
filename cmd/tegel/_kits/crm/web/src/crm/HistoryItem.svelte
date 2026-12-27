<!-- @component An entry of the timeline. `customers` shows the customer, for a list about several; with `changed` it can be changed by who wrote it. -->
<script lang="ts">
  import ArrowRight from "@lucide/svelte/icons/arrow-right";
  import File from "@lucide/svelte/icons/file";
  import Mail from "@lucide/svelte/icons/mail";
  import Paperclip from "@lucide/svelte/icons/paperclip";
  import Pencil from "@lucide/svelte/icons/pencil";
  import Phone from "@lucide/svelte/icons/phone";
  import StickyNote from "@lucide/svelte/icons/sticky-note";
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Users from "@lucide/svelte/icons/users";
  import Button from "../tegel/ui/Button.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Menu from "../tegel/ui/Menu.svelte";
  import MenuItem from "../tegel/ui/MenuItem.svelte";
  import Textarea from "../tegel/ui/Textarea.svelte";
  import TimelineItem from "../tegel/ui/TimelineItem.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { daysFromNow, format, link, Sentence, t, workspace } from "../workspace";
  import { api, fileUrl, type Entry } from "./api";
  import { happened, upper } from "./words";

  let { entry: e, who, deals = false, customers = false, changed }: { entry: Entry; who: string; deals?: boolean; customers?: boolean; changed?: () => void } = $props();

  const icons = { note: StickyNote, call: Phone, meeting: Users, file: Paperclip, email: Mail, change: ArrowRight };
  const time = $derived(`${daysFromNow(e.at) > -2 ? upper(format.ago(e.at)) : format.shortDate(e.at)} ${format.time(e.at)}`);
  const mine = $derived(changed && e.kind !== "change" && workspace.can("crm.edit") && (e.author === workspace.me.id || workspace.can("workspace.admin")));
  let text = $state<string>();

  async function run(what: () => Promise<unknown>) {
    try {
      await what();
      changed?.();
    } catch (error) {
      toast.bad((error as Error).message);
    }
  }
  async function remove() {
    const about = e.kind === "email" ? t("The email stays sent. Only the trace of it here is deleted.") : t("It is gone for good, with any files.");
    if (await confirm({ title: t("Delete this from the timeline?"), text: about, action: t("Delete"), danger: true })) await run(() => api.deleteEntry(e.id));
  }
</script>

{#snippet title()}<Sentence name={e.data.automation || who} text={(name) => happened(e, name)} />{/snippet}
{#snippet dots()}<Icon name="more" />{/snippet}
{#snippet menu()}
  <Menu button={dots} label={t("More")} variant="ghost" square align="end">
    {#if e.kind !== "email"}<MenuItem icon={Pencil} onclick={() => { text = e.text; }}>{t("Change")}</MenuItem>{/if}
    <MenuItem icon={Trash2} danger onclick={() => void remove()}>{t("Delete")}</MenuItem>
  </Menu>
{/snippet}

<TimelineItem {title} {time} at={e.at} icon={icons[e.kind]} small={e.kind === "change"} after={mine ? menu : undefined}>
  {#if customers}<a class="ui-link" href={link(`customers/${e.customer}`)}>{e.customerName}</a>{/if}
  {#if e.kind === "email"}<b>{e.data.subject}</b>{/if}
  {#if e.text}<p class={["text", customers && "short"]}>{e.text}</p>{/if}
  {#if e.files.length}
    <div class="ui-row">
      {#each e.files as file (file.id)}
        <Button small href={fileUrl(file.id)} target="_blank" rel="noreferrer"><File class="ui-icon" /><span class="file">{file.name}</span><span class="ui-muted">{format.size(file.size)}</span></Button>
      {/each}
    </div>
  {/if}
  {#if deals && e.kind !== "change" && e.dealName}<a class="ui-link" href={link(`deals?deal=${e.deal}`)}>{e.dealName}</a>{/if}
  {#if e.mail === "queued"}<span class="ui-muted">{t("On its way")}</span>
  {:else if e.mail === "failed"}
    <span class="ui-row failed">{t("It couldn't be sent.")}{#if mine}<Button small onclick={() => void run(() => api.retryEmail(e.id))}>{t("Try again")}</Button>{/if}</span>
  {/if}
</TimelineItem>
{#if text !== undefined}
  <FormDialog open title={t("Change text")} onsave={async () => { await api.rewrite(e.id, text ?? ""); changed?.(); }} onclose={() => { text = undefined; }}>
    <Field label={t("Text")}><Textarea bind:value={text} rows={6} maxlength={20_000} autofocus /></Field>
  </FormDialog>
{/if}

<style>
  .text {
    white-space: pre-line;
  }
  .short {
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    white-space: normal;
    color: var(--ink-2);
  }
  .file {
    overflow: hidden;
    max-width: 16rem;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .failed {
    color: var(--bad);
  }
</style>
