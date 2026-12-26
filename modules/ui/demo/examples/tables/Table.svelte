<script lang="ts">
  import Button from '../../../browser/ui/Button.svelte'
  import Table from '../../../browser/ui/Table.svelte'
</script>

<div class="ui-stack">
<Table label="Devices" caption>
  <thead><tr><th scope="col">Name</th><th scope="col">Last seen</th><th scope="col" class="ui-end">Books</th></tr></thead>
  <tbody>
    <tr><th scope="row">Kobo</th><td>Today</td><td class="ui-end">112</td></tr>
    <tr><th scope="row">Telephone</th><td>Last week</td><td class="ui-end">9</td></tr>
  </tbody>
</Table>
<p>All of a row can be a link, with a button of its own beside it.</p>
<Table label="Lists">
  <tbody>
    <tr><td><a class="ui-table-link" href="/content">To read</a></td><td class="ui-end">12 books</td><td class="ui-end"><Button small>Rename</Button></td></tr>
    <tr><td><a class="ui-table-link" href="/forms">Borrowed</a></td><td class="ui-end">3 books</td><td class="ui-end"><Button small>Rename</Button></td></tr>
  </tbody>
</Table>
</div>
