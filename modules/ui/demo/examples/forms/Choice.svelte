<script lang="ts">
  import Choice from '../../../browser/ui/Choice.svelte'

  let period = $state('month')
</script>

<div class="ui-stack" style:justify-items="start">
  <Choice label="Period" bind:value={period} options={[{ value: 'week', label: 'Week' }, { value: 'month', label: 'Month' }, { value: 'year', label: 'Year' }]} />
  <Choice label="View" value="list" options={[{ value: 'list', label: 'List', icon: 'menu' }, { value: 'table', label: 'Table', icon: 'columns' }, { value: 'map', label: 'Map', disabled: true }]} />
  <Choice label="It may" caption help="It answers questions about what is here." value="look" options={[{ value: 'look', label: 'Only look' }, { value: 'change', label: 'Look and change' }]} />
</div>
