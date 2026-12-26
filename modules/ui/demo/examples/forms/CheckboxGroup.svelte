<script lang="ts">
  import CheckboxGroup from '../../../browser/ui/CheckboxGroup.svelte'

  let formats = $state(['epub'])
  let days = $state<string[]>([])
</script>

<div class="ui-stack">
  <CheckboxGroup label="Formats" bind:value={formats} options={[{ value: 'epub', label: 'EPUB', help: 'Always kept.', disabled: true }, { value: 'cbz', label: 'CBZ' }, { value: 'pdf', label: 'PDF', help: 'Can’t be read in the browser.' }]} />
  <CheckboxGroup label="Days" row bind:value={days} options={['Monday', 'Wednesday', 'Friday'].map((day) => ({ value: day, label: day }))} />
  <p class="ui-muted">Chosen: {[...formats, ...days].join(', ')}</p>
</div>
