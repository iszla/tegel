<!-- @component A comment, with its replies. -->
<script lang="ts">
  import Pencil from "@lucide/svelte/icons/pencil";
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Avatar from "../tegel/ui/Avatar.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Menu from "../tegel/ui/Menu.svelte";
  import MenuItem from "../tegel/ui/MenuItem.svelte";
  import Timeline from "../tegel/ui/Timeline.svelte";
  import TimelineItem from "../tegel/ui/TimelineItem.svelte";
  import { t, workspace } from "../workspace";
  import Actor from "./Actor.svelte";
  import { api, type Comment } from "./api";
  import CommentItem from "./CommentItem.svelte";
  import { nameOf } from "./names.svelte";
  import { when } from "./words";
  import Writer from "./Writer.svelte";

  let { comment: c, replies = [], editable, run, onreply }: { comment: Comment; replies?: Comment[]; editable: boolean; run: (what: () => Promise<unknown>) => void; /** Only for a comment, not for a reply. */ onreply?: (text: string) => Promise<unknown> } = $props();

  let editing = $state(false);
  let replying = $state(false);

  async function remove() {
    if (await confirm({ title: t("Delete this comment?"), action: t("Delete"), danger: true })) run(() => api.deleteComment(c.id));
  }
</script>

{#snippet dots()}<Icon name="more" />{/snippet}
{#snippet menu()}
  <Menu button={dots} label={t("More")} variant="ghost" small square align="end">
    <MenuItem icon={Pencil} onclick={() => { editing = true; }}>{t("Edit")}</MenuItem>
    <MenuItem icon={Trash2} danger onclick={() => void remove()}>{t("Delete")}</MenuItem>
  </Menu>
{/snippet}

<TimelineItem time={`${when(c.created)}${c.edited ? ` · ${t("edited")}` : ""}`} at={c.created} after={editable && !c.deleted && !editing && c.author === workspace.me.id ? menu : undefined}>
  {#snippet before()}<Avatar id={c.author} name={nameOf(c.author)} size="sm" />{/snippet}
  {#snippet title()}{#if c.deleted}<span class="ui-muted">{onreply ? t("This comment was deleted.") : t("A reply was deleted.")}</span>{:else}<Actor id={c.author} automation={c.automation} />{/if}{/snippet}
  {#if editing}
    <Writer text={c.body} label={t("Comment")} action={t("Save")} rows={3} onsave={async (text) => { await api.editComment(c.id, text); run(async () => {}); }} onclose={() => { editing = false; }} />
  {:else if !c.deleted}
    <!-- The server made it, and took away what could do harm. -->
    <div class="ui-prose">{@html c.html}</div>
  {/if}
  {#if replies.length}
    <Timeline label={t("Replies")}>{#each replies as reply (reply.id)}<CommentItem comment={reply} {editable} {run} />{/each}</Timeline>
  {/if}
  {#if onreply && editable && !c.deleted}
    {#if replying}<Writer label={t("Reply…")} action={t("Reply")} rows={2} onsave={onreply} onclose={() => { replying = false; }} />
    {:else}<Button small variant="ghost" onclick={() => { replying = true; }}>{t("Reply")}</Button>{/if}
  {/if}
</TimelineItem>
