<script lang="ts">
  import Sideways from '../../../browser/ui/Sideways.svelte'
  import Table from '../../../browser/ui/Table.svelte'
</script>

<div>
  <Table label="Years" id="years"><tbody><tr>{#each { length: 40 }, i}<td>{1987 + i}</td>{/each}</tr></tbody></Table>
  <Sideways controls="years" label="Scroll the years" />
</div>
