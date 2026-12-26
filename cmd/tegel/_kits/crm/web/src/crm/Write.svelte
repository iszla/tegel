<!-- @component Writes a note, a call or a meeting on the timeline, or adds files. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import FileDrop from "../tegel/ui/FileDrop.svelte";
  import { Action } from "../tegel/ui/load.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import Textarea from "../tegel/ui/Textarea.svelte";
  import { t } from "../workspace";
  import { api } from "./api";

  let { customer, deal, onsaved }: { customer: string; deal?: string; onsaved: () => Promise<void> } = $props();

  let kind = $state<"note" | "call" | "meeting" | "file">("note");
  let text = $state("");
  let files = $state.raw<File[]>([]);
  const save = new Action();
  const hint = $derived({ note: t("Write a note…"), call: t("What was said?"), meeting: t("What was decided?"), file: t("About the files (optional)") }[kind]);
  const ready = $derived(kind === "file" ? files.length > 0 : text.trim() !== "");

  async function submit(event?: SubmitEvent) {
    event?.preventDefault();
    if (!ready) return;
    const done = await save.run(() => (kind === "file" ? api.upload(files, { customer, deal, text }) : api.write({ customer, deal, kind, text })));
    if (!done) return;
    text = "";
    files = [];
    kind = "note";
    await onsaved();
  }
  function onkeydown(event: KeyboardEvent) {
    if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) void submit();
  }
  // Files can be dropped whatever is being written.
  function ondragenter(event: DragEvent) {
    if (event.dataTransfer?.types.includes("Files")) kind = "file";
  }
</script>

<form class="ui-stack write" onsubmit={submit} {ondragenter}>
  <Choice label={t("What to write")} bind:value={kind} options={[{ value: "note", label: t("Note") }, { value: "call", label: t("Call") }, { value: "meeting", label: t("Meeting") }, { value: "file", label: t("File") }]} />
  {#if kind === "file"}
    <FileDrop multiple onfiles={(more) => { files = [...files, ...more]; }} />
    {#if files.length}<div class="ui-row">{#each files as file (file)}<Tag text={file.name} onremove={() => { files = files.filter((other) => other !== file); }} />{/each}</div>{/if}
  {/if}
  <Textarea bind:value={text} rows={2} grow aria-label={hint} placeholder={hint} maxlength={20_000} {onkeydown} />
  <Failure text={save.error} />
  {#if text.trim() || kind === "file"}<div class="send"><Button type="submit" variant="primary" busy={save.busy} disabled={!ready}>{t("Save")}</Button></div>{/if}
</form>

<style>
  .write {
    gap: 0.6rem;
    padding: 0.75rem;
    border: 1px solid var(--line);
    border-radius: var(--radius-lg);
  }
  .send {
    justify-self: end;
    align-self: end;
  }
</style>
