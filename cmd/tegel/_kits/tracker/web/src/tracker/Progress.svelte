<!-- @component How much of what is under a task is done. What the reader can't see is counted apart. -->
<script lang="ts">
  import ProgressBar from "../tegel/ui/ProgressBar.svelte";
  import { t } from "../workspace";
  import type { Task } from "./api";

  let { task }: { task: Task } = $props();

  const p = $derived(task.progress);
  const about = $derived(
    [
      t("{done} of {total} done", { done: p.done, total: p.total }),
      p.points > 0 && t("{done} of {total} points", { done: p.donePoints, total: p.points }),
      p.hidden > 0 && t("{hidden} more you can't see", { hidden: p.hidden }),
    ]
      .filter(Boolean)
      .join(", "),
  );
</script>

{#if p.total > 0 || p.hidden > 0}
  <span class="progress" title={about}>
    <span class="bar"><ProgressBar bare label={about} value={p.total ? p.done / p.total : 0} tone="ok" /></span>
    <span class="ui-num" aria-hidden="true">{p.done}/{p.total}</span>
    {#if p.hidden > 0}<span aria-hidden="true">{t("+{hidden} hidden", { hidden: p.hidden })}</span>{/if}
  </span>
{/if}

<style>
  .progress {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
    color: var(--muted);
    font-size: var(--ui-small);
    white-space: nowrap;
  }
  .bar {
    width: 3.5rem;
  }
</style>
