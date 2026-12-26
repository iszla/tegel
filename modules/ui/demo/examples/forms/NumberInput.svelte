<script lang="ts">
  import Field from '../../../browser/ui/Field.svelte'
  import NumberInput from '../../../browser/ui/NumberInput.svelte'

  let rate = $state<number | undefined>(1250)
</script>

<div class="ui-stack">
  <Field label="Hourly rate" help="Try 1 234,5 and 1,234.5, and the arrow keys.">
    <NumberInput bind:value={rate} min={0} step={10} decimals={2} after="kr" />
  </Field>
  <p>The value is <code>{rate ?? 'undefined'}</code></p>
</div>
