<script lang="ts">
  import { Action, Load } from '../browser/ui/load.svelte'

  let { fetch, id, action = async () => {} }: { fetch: (id: number) => Promise<string>; id: number; action?: () => Promise<void> } = $props()
  const load = new Load(() => fetch(id))
  const act = new Action()
</script>

<p>{load.loading ? 'loading' : 'still'} {load.data ?? '-'} {load.error ?? '-'}</p>
<button onclick={() => void act.run(action)}>{act.busy ? 'busy' : 'idle'} {act.error ?? '-'}</button>
