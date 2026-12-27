<!-- @component A task's description, and a place to change it. -->
<script lang="ts">
  import Pencil from "@lucide/svelte/icons/pencil";
  import Button from "../tegel/ui/Button.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { t } from "../workspace";
  import type { Task } from "./api";
  import Writer from "./Writer.svelte";

  let { task, editable, onsave }: { task: Task; editable: boolean; onsave: (text: string) => Promise<unknown> } = $props();

  let editing = $state(false);
  const edit = () => { editing = true; };
</script>

{#if editing}
  <Writer text={task.description} label={t("Describe the task. @ mentions somebody, and keys such as BE-12 become links.")} action={t("Save")} hint={t("Markdown · Ctrl+Enter saves")} rows={10} empty {onsave} onclose={() => { editing = false; }} />
{:else if task.descriptionHtml}
  <div class="description">
    <!-- The server made it, and took away what could do harm. -->
    <div class="ui-prose">{@html task.descriptionHtml}</div>
    {#if editable}<Button small variant="ghost" onclick={edit}><Pencil class="ui-icon" />{t("Edit the description")}</Button>{/if}
  </div>
{:else if editable}
  <div><Button variant="ghost" onclick={edit}><Icon name="plus" />{t("Add a description…")}</Button></div>
{:else}
  <p class="ui-muted">{t("No description.")}</p>
{/if}

<style>
  .description {
    display: grid;
    gap: 0.5rem;
    justify-items: start;
  }
  .description > :global(.ui-button) {
    margin-inline-start: -0.9em;
  }
</style>
