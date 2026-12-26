<!-- @component One of a task's properties that is picked from a list. -->
<script lang="ts">
  import type { Snippet } from "svelte";
  import Fact from "../tegel/ui/Fact.svelte";
  import type { Choice } from "./choices";
  import Picker from "./Picker.svelte";

  let { label, value, editable, choices, search, onpick, children }: { label: string; value: string; editable: boolean; choices?: Choice[]; search?: (text: string) => Promise<Choice[]>; onpick: (id: string) => void; children: Snippet } = $props();
</script>

<Fact {label}>
  {#if editable}
    <span class="pick"><Picker {label} {value} {choices} {search} button={children} variant="ghost" align="start" onpick={(choice) => { if (choice.id !== value) onpick(choice.id); }} /></span>
  {:else}{@render children()}{/if}
</Fact>

<style>
  /* The text stands under the others' and gets the button's edge when it is used. */
  .pick > :global(.ui-button) {
    justify-content: start;
    max-width: 100%;
    margin-inline-start: -0.9em;
    font-weight: 400;
    text-align: start;
    white-space: normal;
  }
</style>
