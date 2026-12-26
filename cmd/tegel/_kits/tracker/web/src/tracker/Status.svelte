<!-- @component A task's status: what it counts as, and its name. -->
<script lang="ts">
  import type { Task } from "./api";
  import { catalog } from "./catalog.svelte";
  import StatusIcon from "./StatusIcon.svelte";

  let { task }: { task: Pick<Task, "category" | "statusId"> } = $props();
</script>

<span class="status"><StatusIcon category={task.category} />{catalog.status(task.statusId)?.name ?? task.statusId}</span>

<style>
  .status {
    display: inline-flex;
    align-items: center;
    vertical-align: middle;
    gap: 0.4rem;
  }
</style>
