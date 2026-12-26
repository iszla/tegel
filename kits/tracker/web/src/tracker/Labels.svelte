<!-- @component A task's labels. Typing adds one with Enter or a comma, and Backspace in an empty field takes the last away. -->
<script lang="ts">
  import Input from "../tegel/ui/Input.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { t } from "../workspace";
  import { api } from "./api";
  import { listLink } from "./nav";

  let { labels, editable, onsave }: { labels: string[]; editable: boolean; onsave: (labels: string[]) => void } = $props();

  const id = $props.id();
  const known = new Load(() => api.labels());
  let text = $state("");

  function add() {
    const label = text.trim().toLowerCase();
    text = "";
    if (label && !labels.includes(label)) onsave([...labels, label]);
  }
  function onkeydown(event: KeyboardEvent) {
    if (event.key === "Enter" || event.key === ",") {
      event.preventDefault();
      add();
    } else if (event.key === "Backspace" && !text && labels.length) onsave(labels.slice(0, -1));
  }
</script>

<span class="ui-row">
  {#each labels as label (label)}<Tag text={label} href={listLink({ label })} onremove={editable ? () => onsave(labels.filter((l) => l !== label)) : undefined} />{/each}
  {#if editable}
    <span class="add"><Input aria-label={t("Add a label")} placeholder={t("Add a label")} list="{id}-known" autocomplete="off" bind:value={text} {onkeydown} onblur={add} /></span>
    <datalist id="{id}-known">{#each known.data ?? [] as { label } (label)}{#if !labels.includes(label)}<option value={label}></option>{/if}{/each}</datalist>
  {/if}
</span>

<style>
  .add {
    flex: 0 1 9rem;
  }
</style>
