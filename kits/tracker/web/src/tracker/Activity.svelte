<!-- @component What was written about a task and what was changed in it, the oldest first, and a place to write. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Timeline from "../tegel/ui/Timeline.svelte";
  import TimelineItem from "../tegel/ui/TimelineItem.svelte";
  import { t } from "../workspace";
  import Actor from "./Actor.svelte";
  import { api, type Change, type Comment, type Task } from "./api";
  import { catalog } from "./catalog.svelte";
  import CommentItem from "./CommentItem.svelte";
  import { fieldsOf } from "./fields.svelte";
  import { periods } from "./lists.svelte";
  import { did, when } from "./words";
  import Writer from "./Writer.svelte";

  let { task, comments, history, editable, changed, run }: { task: Task; comments: Comment[]; history: Change[]; editable: boolean; changed: () => Promise<unknown>; run: (what: () => Promise<unknown>) => void } = $props();

  let show = $state<"all" | "comments" | "history">("all");
  let writing = $state(false);

  type Item = { at: string; key: string; comment?: Comment; change?: Change };
  const items = $derived.by(() => {
    const all: Item[] = [];
    if (show !== "history") for (const comment of comments) if (!comment.parentId) all.push({ at: comment.created, key: comment.id, comment });
    if (show !== "comments") for (const change of history) all.push({ at: change.time, key: `change-${change.seq}`, change });
    return all.sort((a, b) => a.at.localeCompare(b.at));
  });
  const n = $derived(comments.filter((c) => !c.deleted).length);
  const label = (id: string) => (catalog.status(id) ?? catalog.type(id) ?? periods.list.find((p) => p.id === id) ?? catalog.project(id))?.name ?? id;
  const send = async (text: string, parent?: string) => {
    await api.addComment(task.id, text, parent);
    await changed();
  };
</script>

{#snippet filter()}
  <Choice label={t("Show")} bind:value={show} options={[{ value: "all", label: t("All") }, { value: "comments", label: t("Comments") }, { value: "history", label: t("History") }]} />
{/snippet}

<Section title={t("Activity")} level={3} sub={n ? t("{n, plural, one {# comment} other {# comments}}", { n }) : undefined} actions={filter}>
  <Timeline label={t("Activity")}>
    {#each items as { key, comment, change } (key)}
      {#if comment}
        <CommentItem {comment} replies={comments.filter((c) => c.parentId === comment.id)} {editable} {run} onreply={(text) => send(text, comment.id)} />
      {:else if change}
        <TimelineItem small icon="right" time={when(change.time)} at={change.time}>
          {#snippet title()}<Actor id={change.actor} automation={change.automation} /> {did(change, label, (id) => fieldsOf([task.projectId]).get(id)?.name)}{/snippet}
        </TimelineItem>
      {/if}
    {/each}
  </Timeline>
  {#if editable}
    {#if writing}<Writer label={t("Write a comment…")} action={t("Comment")} hint={t("@ to mention · Ctrl+Enter sends")} onsave={send} onclose={() => { writing = false; }} />
    {:else}<div><Button onclick={() => { writing = true; }}>{t("Write a comment…")}</Button></div>{/if}
  {/if}
</Section>
