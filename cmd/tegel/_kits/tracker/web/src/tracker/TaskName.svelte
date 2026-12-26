<!-- @component A task on a line: what it is, its key, and its title as a link when it has an address. -->
<script lang="ts">
  import type { Task } from "./api";
  import TypeIcon from "./TypeIcon.svelte";
  import { blockedBy } from "./words";

  let { task, href, id, row = false }: { task: Pick<Task, "typeId" | "key" | "title" | "blockers">; href?: string; id?: string; /** In a table, all of the row is the link. */ row?: boolean } = $props();
</script>

<span class="task">
  <TypeIcon id={task.typeId} />
  <span class="key">{task.key}</span>
  {#if href}<a {id} {href} class={["title", row ? "ui-table-link" : "link"]}>{task.title}</a>{:else}<span class="title">{task.title}</span>{/if}
  {#if task.blockers > 0}<span class="blocked">{blockedBy(task.blockers)}</span>{/if}
</span>

<style>
  .task {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    min-width: 0;
  }
  .key {
    color: var(--muted);
    font-family: var(--font-mono);
    font-size: var(--ui-small);
    white-space: nowrap;
  }
  .title {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .link {
    color: inherit;
    text-decoration: none;
  }
  .link:hover {
    text-decoration: underline;
  }
  .blocked {
    color: var(--bad);
    font-size: var(--ui-small);
    font-weight: 500;
    white-space: nowrap;
  }
</style>
