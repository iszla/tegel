<script lang="ts">
  import Button from '../../../browser/ui/Button.svelte'
  import Checkbox from '../../../browser/ui/Checkbox.svelte'
  import Field from '../../../browser/ui/Field.svelte'
  import Icon from '../../../browser/ui/Icon.svelte'
  import Popover from '../../../browser/ui/Popover.svelte'
  import Select from '../../../browser/ui/Select.svelte'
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
