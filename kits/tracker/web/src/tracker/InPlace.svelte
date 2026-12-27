<!-- @component A value that is changed where it stands, and saved when the reader leaves it or presses Enter. Escape takes the change back. -->
<script lang="ts">
  import DateInput from "../tegel/ui/DateInput.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import NumberInput from "../tegel/ui/NumberInput.svelte";

  let { label, value, kind = "text", required = false, placeholder, after, onsave }: {
    label: string;
    /** A number is written "2.5", and a day "2026-12-31". */
    value: string;
    kind?: "text" | "number" | "date" | "url";
    /** An empty one is put back instead of saved. */
    required?: boolean;
    placeholder?: string;
    after?: string;
    /** Once it is done, `value` is shown again: the new one, or the old one if it failed. */
    onsave: (value: string) => Promise<unknown>;
  } = $props();

  let draft = $derived(value);

  async function done() {
    draft = draft.trim();
    if (required && !draft) draft = value;
    if (draft === value) return;
    await onsave(draft);
    draft = value;
  }
  function onkeydown(event: KeyboardEvent) {
    if (event.key === "Enter") {
      event.preventDefault();
      (event.target as HTMLElement).blur();
    } else if (event.key === "Escape" && draft !== value) {
      event.preventDefault();
      event.stopPropagation();
      draft = value;
    }
  }
</script>

<span class="in-place" role="presentation" onfocusout={() => void done()} {onkeydown}>
  {#if kind === "number"}
    <NumberInput aria-label={label} min={0} {placeholder} {after} bind:value={() => (draft === "" ? undefined : Number(draft)), (n) => { draft = n === undefined ? "" : String(n); }} />
  {:else if kind === "date"}
    <DateInput aria-label={label} bind:value={draft} />
  {:else}
    <Input type={kind} aria-label={label} {placeholder} autocomplete="off" bind:value={draft} />
  {/if}
</span>

<style>
  .in-place {
    display: block;
    min-width: 0;
  }
  /* Looks like text until it is used. */
  .in-place :global(.ui-input:not(:hover, :focus)) {
    border-color: transparent;
    background: none;
  }
  .in-place :global(.ui-input) {
    margin-inline-start: -0.6rem;
    text-align: start;
  }
</style>
