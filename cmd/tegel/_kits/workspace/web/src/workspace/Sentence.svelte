<!--
@component
A text with somebody's name in bold, wherever the language puts it:
`<Sentence name={who} text={(name) => t("{name} wrote", { name })} />`.
-->
<script lang="ts">
  let { name, text }: { name: string; text: (name: string) => string } = $props();

  // Stands for the name while it is translated.
  const MARK = "\u0001";
  const parts = $derived(text(MARK).split(MARK));
</script>

{#each parts as part, i (i)}{#if i}<b>{name}</b>{/if}{part}{/each}
