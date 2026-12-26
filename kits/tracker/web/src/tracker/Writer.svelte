<!-- @component Writes a comment or a description. It stays open with the reason when the text can't be saved. -->
<script lang="ts">
  import { untrack } from "svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import { Action } from "../tegel/ui/load.svelte";
  import { t } from "../workspace";
  import MarkdownInput from "./MarkdownInput.svelte";

  let { text = "", label, action, hint, rows = 4, empty = false, onsave, onclose }: { text?: string; label: string; action: string; hint?: string; rows?: number; /** Whether nothing can be saved. */ empty?: boolean; onsave: (text: string) => Promise<unknown>; onclose: () => void } = $props();

  let draft = $state(untrack(() => text));
  const saving = new Action();
  async function save() {
    if ((empty || draft.trim()) && (await saving.run(() => onsave(draft)))) onclose();
  }
</script>

<form class="writer" onsubmit={(event) => { event.preventDefault(); void save(); }}>
  <MarkdownInput bind:value={draft} {label} {rows} autofocus onsend={save} oncancel={() => { if (draft === text) onclose(); }} />
  <Failure text={saving.error} />
  <div class="ui-row foot">
    {#if hint}<span class="ui-muted hint">{hint}</span>{/if}
    <Button variant="ghost" onclick={onclose}>{t("Cancel")}</Button>
    <Button type="submit" variant="primary" busy={saving.busy} disabled={!empty && !draft.trim()}>{action}</Button>
  </div>
</form>

<style>
  .writer {
    display: grid;
    gap: 0.5rem;
    width: 100%;
  }
  .foot {
    justify-content: end;
  }
  .hint {
    margin-inline-end: auto;
    font-size: var(--ui-small);
  }
</style>
