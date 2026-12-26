<script lang="ts">
  import Button from '../../../browser/ui/Button.svelte'
  import { choose, confirm } from '../../../browser/ui/confirm.svelte'
  import { toast } from '../../../browser/ui/toast.svelte'

  async function remove() {
    const yes = await confirm({ title: 'Delete the list?', text: 'The books in it are kept.', action: 'Delete', danger: true })
    if (yes) toast.ok('Deleted')
  }
  async function stop() {
    const files = await choose({ title: 'Stop the download?', answers: [{ value: 'keep', label: 'Keep the files' }, { value: 'drop', label: 'Delete them too', variant: 'danger' }] })
    if (files) toast.ok(files === 'keep' ? 'Stopped' : 'Stopped, and the files are gone')
  }
</script>

<div class="ui-row">
  <Button variant="danger" onclick={remove}>Delete the list</Button>
  <Button onclick={stop}>More than one answer</Button>
</div>
