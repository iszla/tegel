<script lang="ts">
  import PeriodNav from '../../../browser/ui/PeriodNav.svelte'
  import { today } from '../../../browser/ui/period'

  let day = $state(today())
</script>

<div class="ui-stack" style:justify-items="start">
  <PeriodNav kind="week" bind:value={day} />
  <PeriodNav kind="month" bind:value={day} />
  <PeriodNav kind="year" bind:value={day} max={today()} />
  <p>The first day is <code>{day}</code></p>
</div>
