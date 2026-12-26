<script lang="ts">
  import Table from '../../../browser/ui/Table.svelte'
</script>

<Table label="Devices" caption>
  <thead><tr><th scope="col">Name</th><th scope="col">Last seen</th><th scope="col" class="ui-end">Books</th></tr></thead>
  <tbody>
    <tr><th scope="row">Kobo</th><td>Today</td><td class="ui-end">112</td></tr>
    <tr><th scope="row">Telephone</th><td>Last week</td><td class="ui-end">9</td></tr>
  </tbody>
</Table>
