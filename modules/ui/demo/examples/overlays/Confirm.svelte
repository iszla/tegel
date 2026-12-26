<script lang="ts">
  import Button from '../../../browser/Button.svelte'
  import { confirm } from '../../../browser/confirm.svelte'
  import { toast } from '../../../browser/toast.svelte'

  async function remove() {
    const yes = await confirm({ title: 'Delete the list?', text: 'The books in it are kept.', action: 'Delete', danger: true })
    if (yes) toast.ok('Deleted')
  }
</script>

<Button variant="danger" onclick={remove}>Delete the list</Button>
