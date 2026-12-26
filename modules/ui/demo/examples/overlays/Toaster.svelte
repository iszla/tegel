<script lang="ts">
  import Button from '../../../browser/ui/Button.svelte'
  import { toast } from '../../../browser/ui/toast.svelte'
</script>

<div class="ui-row">
  <Button onclick={() => toast.ok('Saved')}>It worked</Button>
  <Button onclick={() => toast.info('Dune was added')}>To know</Button>
  <Button onclick={() => toast.warn('Two files were skipped')}>Careful</Button>
  <Button onclick={() => toast.bad('The server didn’t answer')}>It failed</Button>
  <Button onclick={() => toast.ok('Moved to the bin', { label: 'Undo', run: () => toast.info('Back again') })}>With something to press</Button>
</div>
