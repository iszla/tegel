<script lang="ts">
  import Button from '../../../browser/ui/Button.svelte'
  import Empty from '../../../browser/ui/Empty.svelte'
</script>

<Empty title="No books yet" icon="search">
  Put some in the folder, or choose them here.
  {#snippet actions()}<Button variant="primary">Add books</Button><Button>Scan the folder</Button>{/snippet}
</Empty>
