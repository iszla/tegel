<!-- @component A task on a board. -->
<script lang="ts">
  import Tag from "../tegel/ui/Tag.svelte";
  import { t } from "../workspace";
  import type { Field, Task } from "./api";
  import Face from "./Face.svelte";
  import FieldValue from "./FieldValue.svelte";
  import Progress from "./Progress.svelte";
  import TypeIcon from "./TypeIcon.svelte";
  import { blockedBy, num } from "./words";

  let { task, fields, lit }: { task: Task; fields: Field[]; lit: boolean } = $props();
</script>

<span class="line">
  <TypeIcon id={task.typeId} />
  <span class="key">{task.key}</span>
  {#if task.blockers > 0}<span class="blocked" title={t("Tasks blocking this one aren't done")}>{blockedBy(task.blockers)}</span>
  {:else if lit}<span class="new">{t("changed just now")}</span>{/if}
</span>
<span>{task.title}</span>
{#each fields as field (field.id)}
  {#if task.fields?.[field.id]?.length}<span class="field" title={field.name}><FieldValue {field} values={task.fields[field.id]} /></span>{/if}
{/each}
<span class="line foot">
  {#if task.size || task.estimate > 0}<Tag text={task.size || num(task.estimate)} />{/if}
  <Progress {task} />
  <span class="who"><Face id={task.assigneeId} /></span>
</span>

<style>
  .line {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    min-width: 0;
  }
  .key {
    color: var(--muted);
    font-family: var(--font-mono);
    font-size: var(--ui-small);
  }
  .blocked,
  .new,
  .who {
    margin-inline-start: auto;
  }
  .blocked,
  .new {
    color: var(--bad);
    font-size: var(--ui-small);
    font-weight: 500;
  }
  .new {
    color: var(--accent-text);
  }
  .field {
    color: var(--ink-2);
    font-size: var(--ui-small);
  }
  .foot {
    margin-top: 0.35rem;
  }
</style>
