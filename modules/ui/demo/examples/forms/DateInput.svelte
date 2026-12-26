<script lang="ts">
  import DateInput from '../../../browser/ui/DateInput.svelte'
  import Field from '../../../browser/ui/Field.svelte'

  let day = $state('2026-12-26')
  let time = $state('14:30')
</script>

<div class="ui-stack">
  <Field label="Day"><DateInput bind:value={day} /></Field>
  <Field label="Time"><DateInput type="time" bind:value={time} /></Field>
  <p>The values are <code>{day}</code> and <code>{time}</code></p>
</div>
