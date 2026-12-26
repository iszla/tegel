<script lang="ts">
  import BulkBar from '../../../browser/ui/BulkBar.svelte'
  import Button from '../../../browser/ui/Button.svelte'

  let count = $state(0)
</script>

<div class="ui-stack">
  <Button onclick={() => { count = 3 }}>Select three</Button>
  <BulkBar {count} onclear={() => { count = 0 }}><Button small>Move</Button><Button small variant="danger">Delete</Button></BulkBar>
</div>
