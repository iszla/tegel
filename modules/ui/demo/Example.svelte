<script lang="ts">
  import { tick } from 'svelte'
  import Button from '../browser/ui/Button.svelte'
  import Card from '../browser/ui/Card.svelte'
  import Section from '../browser/ui/Section.svelte'
  import type { Example } from './examples'

  let { example }: { example: Example } = $props()

  let code = $state(false)

  // From the search on another page: the address had its #name before this was there.
  $effect(() => { void tick().then(() => { if (location.hash === `#${example.name}`) document.getElementById(example.name)?.scrollIntoView() }) })
</script>

<div id={example.name} class="example">
  <Section title={example.name} sub={example.about}>
    {#snippet actions()}<Button small variant="ghost" aria-expanded={code} aria-label="Code of {example.name}" onclick={() => { code = !code }}>Code</Button>{/snippet}
    <Card><example.component /></Card>
    {#if code}<pre>{example.code}</pre>{/if}
  </Section>
</div>

<style>
  .example { scroll-margin-top: 4.5rem; }
  pre { margin: 0; padding: 1rem; overflow-x: auto; border: 1px solid var(--line); border-radius: var(--radius); background: var(--surface-2); }
</style>
