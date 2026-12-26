<script lang="ts">
  import Radio from '../../../browser/ui/Radio.svelte'

  let where = $state('keep')
  let size = $state(1)
</script>

<div class="ui-stack">
  <Radio label="Where files go" bind:value={where} options={[
    { value: 'keep', label: 'Stay where they are', help: 'Nothing on the disk changes.' },
    { value: 'move', label: 'Move to the library', help: 'In a folder for each author.' },
    { value: 'cloud', label: 'The cloud', disabled: true },
  ]} />
  <Radio row label="Size" bind:value={size} options={[{ value: 1, label: 'Small' }, { value: 2, label: 'Large' }]} />
</div>
