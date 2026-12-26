<script lang="ts">
  import Tag from '../../../browser/ui/Tag.svelte'

  let filters = $state(['Unread', 'EPUB', 'Tove Jansson'])
</script>

<div class="ui-stack">
  <div class="ui-row">
    <Tag text="Fantasy" /><Tag text="New" tone="accent" /><Tag text="Waiting" tone="info" dot /><Tag text="Done" tone="ok" dot /><Tag text="Late" tone="warn" dot /><Tag text="Failed" tone="bad" dot /><Tag text="A link" href="/forms" tone="accent" />
  </div>
  <div class="ui-row">
    {#each filters as filter (filter)}<Tag text={filter} onremove={() => { filters = filters.filter((other) => other !== filter) }} />{:else}<span class="ui-muted">No filters</span>{/each}
  </div>
</div>
