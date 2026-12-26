<script lang="ts">
  import Field from '../../../browser/ui/Field.svelte'
  import Select from '../../../browser/ui/Select.svelte'

  let format = $state('epub')
</script>

<div class="ui-stack">
  <Field label="Format">
    <Select bind:value={format} options={[{ value: 'epub', label: 'EPUB' }, { value: 'cbz', label: 'CBZ' }, { value: 'pdf', label: 'PDF', disabled: true }]} />
  </Field>
  <Field label="With groups">
    <Select value="sv">
      <optgroup label="Nordic"><option value="sv">Swedish</option><option value="fi">Finnish</option></optgroup>
      <optgroup label="Other"><option value="en">English</option></optgroup>
    </Select>
  </Field>
</div>
