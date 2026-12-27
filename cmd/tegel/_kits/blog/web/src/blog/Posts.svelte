<!-- @component All posts, the last changed first. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import DataTable, { type Column } from "../tegel/ui/DataTable.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { api, type Post } from "./api";
  import { link } from "./nav";
  import { stateOf, time } from "./state";

  const load = new Load(api.list);
  const columns: Column<Post>[] = [
    { key: "title", label: "Title" },
    { key: "state", label: "State", cell: state },
    { key: "author", label: "Author", value: (post) => post.authorName ?? post.authorId },
    { key: "updated", label: "Updated", value: (post) => post.updatedAt, text: (post) => time(post.updatedAt), desc: true },
  ];
</script>

{#snippet state(post: Post)}<Tag dot {...stateOf(post)} />{/snippet}

<svelte:head><title>Posts</title></svelte:head>
<div class="ui-stack">
  <PageHead title="Posts"><Button variant="primary" href={link("new")}><Icon name="plus" />New post</Button></PageHead>
  <Failure text={load.error} onretry={load.reload} />
  {#if !load.error}
    <DataTable label="Posts" rows={load.data ?? []} {columns} key={(post) => post.id} href={(post) => link(post.id)} size={50} loading={!load.data}>
      {#snippet empty()}No posts yet.{/snippet}
    </DataTable>
  {/if}
</div>
