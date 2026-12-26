<script lang="ts">
  import Button from '../../../browser/Button.svelte'
  import Section from '../../../browser/Section.svelte'
</script>

<Section title="Devices" sub="Those that are signed in as you." level={3}>
  {#snippet actions()}<Button small>Add</Button>{/snippet}
  <p>A Kobo and a telephone.</p>
</Section>
