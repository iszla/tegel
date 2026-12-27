<!-- @component Who did something. What an automation does it does in its owner's name, and an AI assistant in its person's. -->
<script lang="ts">
  import { Sentence, t } from "../workspace";
  import { nameOf } from "./names.svelte";

  let { id, automation }: { id: string; automation?: string } = $props();

  const who = $derived(nameOf(id) || t("System"));
</script>

{#if !automation}<b>{who}</b>
{:else if automation === "mcp:assistant"}<Sentence name={who} text={(name) => t("{name} through an AI assistant", { name })} />
{:else}<span title={who}><Sentence name={automation} text={(name) => t("The automation {automation}", { automation: name })} /></span>{/if}
