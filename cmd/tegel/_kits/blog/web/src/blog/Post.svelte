<!-- @component One post, or a new one: loads it, and then `Editor` has it. -->
<script lang="ts">
  import Failure from "../tegel/ui/Failure.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Skeleton from "../tegel/ui/Skeleton.svelte";
  import { api } from "./api";
  import Editor from "./Editor.svelte";

  let { id }: { id: string } = $props();
  const load = new Load(async () => ({ post: id === "new" ? undefined : await api.get(id) }));
</script>

{#if load.data}<Editor first={load.data.post} />
{:else if load.error}<Failure text={load.error} onretry={load.reload} />
{:else}<Skeleton />{/if}
