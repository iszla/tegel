<!--
@component
Writes one post: its title, summary, address, tags and text. The server stores
TipTap's JSON and renders it to HTML when publishing.
-->
<script lang="ts">
  import { onMount, untrack } from "svelte";
  import Aside from "../tegel/ui/Aside.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import DateInput from "../tegel/ui/DateInput.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Action } from "../tegel/ui/load.svelte";
  import Notice from "../tegel/ui/Notice.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import Textarea from "../tegel/ui/Textarea.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { api, type Draft, type Post } from "./api";
  import { getMe } from "./me";
  import { link, router } from "./nav";
  import { stateOf, time } from "./state";
  import TextEditor from "./TextEditor.svelte";

  let { first }: { first?: Post } = $props();
  const id = $props.id();
  const fields = (post?: Post) => ({
    title: post?.title ?? "",
    summary: post?.summary ?? "",
    slug: post?.slug ?? "",
    tags: post?.tags?.join(", ") ?? "",
    body: (post?.body ?? { type: "doc", content: [{ type: "paragraph" }] }) as Draft["body"],
  });

  let post = $state.raw(untrack(() => first));
  let draft = $state(untrack(() => fields(first)));
  /** What the server has. */
  let saved = $state(untrack(() => JSON.stringify(fields(first))));
  let at = $state("");
  let form = $state<HTMLFormElement>();
  const action = new Action();

  const me = getMe();
  const editor = $derived(me().role === "editor");
  const locked = $derived(!editor && post?.state === "published");
  const dirty = $derived(JSON.stringify(draft) !== saved);
  const live = $derived(post && post.state !== "draft" && post.state !== "unpublished");

  onMount(() => router.guard(() => !dirty || window.confirm("Leave without saving your changes?")));

  async function store() {
    const sent = JSON.stringify(draft);
    const body: Draft = { ...$state.snapshot(draft), tags: draft.tags.split(",").map((tag) => tag.trim()).filter(Boolean) };
    const had = post;
    post = had ? await api.update(had.id, body) : await api.create(body);
    // What was written while it was being saved is kept, and still unsaved.
    if (JSON.stringify(draft) === sent) {
      const { body: _, ...rest } = fields(post);
      Object.assign(draft, rest);
      saved = JSON.stringify(draft);
    } else saved = sent;
    return post;
  }
  /** The post as the server has it, once what is written here is saved. */
  const current = async () => (dirty || !post ? await store() : post);

  /** Does what a button says. The form's fields have to be right first. */
  async function run(done: string, what: () => Promise<unknown>) {
    if (!form?.reportValidity()) return;
    const isNew = !post;
    if (await action.run(what)) toast.ok(done);
    if (isNew && post && !dirty) router.navigate(link(post.id), { replace: true });
  }
  const publish = (when?: string) =>
    run(when ? "Scheduled." : "Published.", async () => {
      post = await api.publish((await current()).id, when && new Date(when).toISOString());
      at = "";
    });
  const unpublish = () => run("Unpublished.", async () => (post = await api.unpublish((await current()).id)));
  const preview = () => run("Preview opened.", async () => window.open((await api.preview((await current()).id)).url, "_blank"));

  async function remove() {
    if (!post || !(await confirm({ title: `Delete “${post.title}”?`, text: "This can't be undone.", action: "Delete post", danger: true }))) return;
    const gone = post.id;
    if (!(await action.run(() => api.remove(gone)))) return;
    saved = JSON.stringify(draft);
    toast.ok("Deleted.");
    router.navigate(link(), { replace: true });
  }
</script>

<svelte:head><title>{post?.title || "New post"}</title></svelte:head>
<svelte:window onbeforeunload={(event) => { if (dirty) event.preventDefault(); }} />

{#snippet state()}
  {#if post}
    <span class="ui-row">
      <Tag dot {...stateOf(post)} />
      {#if post.publishAt && live}{time(post.publishAt)}{/if}
      {#if post.state === "published"}<a class="ui-link" href={post.url}>View</a>{/if}
    </span>
  {/if}
{/snippet}

<!-- The fields name their form: the text's dialogs have forms too, and those can't be inside another. -->
<form {id} bind:this={form} onsubmit={(event) => { event.preventDefault(); void run("Saved.", store); }}></form>
<div class="ui-stack">
  <PageHead title={post ? "Edit post" : "New post"} back={{ href: link(), label: "Posts" }} sub={post && state}>
    {#if !locked}
      {#if post}<Button busy={action.busy} onclick={preview}>Preview</Button>{/if}
      <Button type="submit" form={id} variant="primary" busy={action.busy}>Save</Button>
    {/if}
  </PageHead>
  <Failure text={action.error} />
  {#if locked}<Notice>Published: only an editor can change it now.</Notice>{/if}
  <Aside>
    <Field label="Title"><Input form={id} bind:value={draft.title} required maxlength={200} disabled={locked} /></Field>
    <TextEditor bind:value={draft.body} disabled={locked} onerror={(text) => (action.error = text)} />
    {#snippet side()}
      <Field label="Summary" optional><Textarea form={id} bind:value={draft.summary} maxlength={500} rows={3} disabled={locked} /></Field>
      <Field label="Address" help="Small letters, numbers and dashes. Empty: made from the title." optional>
        <Input form={id} bind:value={draft.slug} pattern="[a-z0-9]+(-[a-z0-9]+)*" title="Small letters, numbers and dashes" disabled={locked} />
      </Field>
      <Field label="Tags" help="With commas between: news, go" optional><Input form={id} bind:value={draft.tags} disabled={locked} /></Field>
      {#if post && editor}
        <Section title="Publish">
          <div class="ui-stack">
            <Field label="Later" optional><DateInput type="datetime-local" bind:value={at} /></Field>
            <div class="ui-row">
              <Button busy={action.busy} onclick={() => void publish(at)}>{at ? "Schedule" : "Publish now"}</Button>
              {#if live}<Button variant="ghost" busy={action.busy} onclick={unpublish}>Unpublish</Button>{/if}
            </div>
          </div>
        </Section>
      {/if}
      {#if post && !locked}<div><Button variant="ghost" busy={action.busy} onclick={remove}>Delete post</Button></div>{/if}
    {/snippet}
  </Aside>
</div>
