<script lang="ts">
  import Button from '../../../browser/Button.svelte'
  import Checkbox from '../../../browser/Checkbox.svelte'
  import Field from '../../../browser/Field.svelte'
  import Icon from '../../../browser/Icon.svelte'
  import Popover from '../../../browser/Popover.svelte'
  import Select from '../../../browser/Select.svelte'
</script>

<div class="ui-row">
  <Popover button="Filters">
    {#snippet children(close)}
      <div class="ui-stack">
        <Field label="Format"><Select value="all" options={[{ value: 'all', label: 'All' }, { value: 'epub', label: 'EPUB' }]} /></Field>
        <Checkbox>Only unread</Checkbox>
        <Button variant="primary" onclick={close}>Done</Button>
      </div>
    {/snippet}
  </Popover>
  <Popover {button} label="What is this?" square variant="ghost">
    <p style:max-width="16rem">Panels stay inside the window, and open upwards when there is more room above.</p>
  </Popover>
</div>

{#snippet button()}<Icon name="info" />{/snippet}
