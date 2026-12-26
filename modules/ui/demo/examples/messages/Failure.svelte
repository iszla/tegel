<script lang="ts">
  import Failure from '../../../browser/ui/Failure.svelte'
  import Skeleton from '../../../browser/ui/Skeleton.svelte'
  import { Load } from '../../../browser/ui/load.svelte'

  let tries = 0
  const load = new Load(async () => {
    await new Promise((done) => setTimeout(done, 500))
    if (tries++ < 1) throw new Error('The server didn’t answer.')
    return 'The second time it worked.'
  })
</script>

<Failure text={load.error} onretry={load.reload} />
{#if load.data}<p>{load.data}</p>{:else if !load.error}<Skeleton lines={2} />{/if}
