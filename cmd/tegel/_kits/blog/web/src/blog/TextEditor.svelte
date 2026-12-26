<!-- @component The text of a post, in TipTap. A new kind of text needs a case in render.go too. -->
<script lang="ts">
  import Bold from "@lucide/svelte/icons/bold";
  import Heading2 from "@lucide/svelte/icons/heading-2";
  import Heading3 from "@lucide/svelte/icons/heading-3";
  import Image from "@lucide/svelte/icons/image";
  import Italic from "@lucide/svelte/icons/italic";
  import Link from "@lucide/svelte/icons/link";
  import List from "@lucide/svelte/icons/list";
  import ListOrdered from "@lucide/svelte/icons/list-ordered";
  import SquareCode from "@lucide/svelte/icons/square-code";
  import TextQuote from "@lucide/svelte/icons/text-quote";
  import { Editor } from "@tiptap/core";
  import ImageNode from "@tiptap/extension-image";
  import StarterKit from "@tiptap/starter-kit";
  import { untrack, type Component } from "svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { api, type Draft, type Image as Uploaded } from "./api";

  let { value = $bindable(), disabled = false, onerror }: { value: Draft["body"]; disabled?: boolean; onerror: (text: string) => void } = $props();

  let editor: Editor | undefined;
  /** What the cursor is in, for the buttons. */
  let within = $state<Record<string, boolean>>({});
  let linking = $state(false);
  let href = $state("");
  let uploading = $state(false);
  let image = $state<Uploaded>();
  let alt = $state("");
  let file: HTMLInputElement;

  const chain = () => editor!.chain().focus();
  type Tool = { label: string; icon: Component; is: [string, object?]; run: () => void };
  const tools: Tool[] = [
    { label: "Bold", icon: Bold, is: ["bold"], run: () => chain().toggleBold().run() },
    { label: "Italic", icon: Italic, is: ["italic"], run: () => chain().toggleItalic().run() },
    { label: "Heading", icon: Heading2, is: ["heading", { level: 2 }], run: () => chain().toggleHeading({ level: 2 }).run() },
    { label: "Subheading", icon: Heading3, is: ["heading", { level: 3 }], run: () => chain().toggleHeading({ level: 3 }).run() },
    { label: "List", icon: List, is: ["bulletList"], run: () => chain().toggleBulletList().run() },
    { label: "Numbered list", icon: ListOrdered, is: ["orderedList"], run: () => chain().toggleOrderedList().run() },
    { label: "Quote", icon: TextQuote, is: ["blockquote"], run: () => chain().toggleBlockquote().run() },
    { label: "Code", icon: SquareCode, is: ["codeBlock"], run: () => chain().toggleCodeBlock().run() },
    { label: "Link", icon: Link, is: ["link"], run: link },
  ];

  function text(element: HTMLElement) {
    const made = untrack(
      () =>
        new Editor({
          element,
          extensions: [StarterKit.configure({ link: { openOnClick: false } }), ImageNode],
          content: $state.snapshot(value),
          editorProps: { attributes: { class: "ui-input ui-prose", role: "textbox", "aria-multiline": "true", "aria-label": "Text" } },
          onUpdate: ({ editor: e }) => (value = e.getJSON() as Draft["body"]),
          onTransaction: ({ editor: e }) => (within = Object.fromEntries(tools.map(({ label, is }) => [label, e.isActive(...is)]))),
        }),
    );
    editor = made;
    $effect(() => made.setEditable(!disabled, false));
    return () => made.destroy();
  }

  function link() {
    if (within.Link) return void chain().unsetLink().run();
    href = "";
    linking = true;
  }
  async function upload() {
    const [chosen] = file.files ?? [];
    file.value = "";
    if (!chosen) return;
    uploading = true;
    try {
      image = await api.upload(chosen);
      alt = "";
    } catch (e) {
      onerror((e as Error).message);
    } finally {
      uploading = false;
    }
  }
</script>

<div class="editor">
  <!-- A press on a tool leaves the focus in the text, so that nothing typed right after it is lost. -->
  <div class="ui-row tools" role="toolbar" tabindex="-1" aria-label="Formatting" onmousedown={(event) => event.preventDefault()}>
    {#each tools as { label, icon: Icon, run } (label)}
      <Button small square variant="ghost" aria-label={label} title={label} aria-pressed={within[label] ?? false} {disabled} onclick={run}><Icon class="ui-icon" /></Button>
    {/each}
    <Button small square variant="ghost" aria-label="Image" title="Image" busy={uploading} {disabled} onclick={() => file.click()}><Image class="ui-icon" /></Button>
    <input bind:this={file} type="file" accept="image/jpeg,image/png" aria-label="Image file" hidden onchange={upload} />
  </div>
  <div {@attach text}></div>
</div>

<FormDialog bind:open={linking} title="Link" size="sm" action="Add link" onsave={() => {
  const { empty } = editor!.state.selection;
  if (empty) chain().insertContent({ type: "text", text: href, marks: [{ type: "link", attrs: { href } }] }).run();
  else chain().setLink({ href }).run();
}}>
  <Field label="Link to" help="https://… or a page here, such as /about"><Input bind:value={href} required pattern="(https?://|mailto:|/).+" title="https://… or /page" /></Field>
</FormDialog>
<FormDialog bind:open={() => !!image, (open) => { if (!open) image = undefined; }} title="Image" size="sm" action="Add image" onsave={() => void chain().setImage({ src: image!.url, alt }).run()}>
  <Field label="Describe it" help="For people who can't see it." optional><Input bind:value={alt} /></Field>
</FormDialog>

<style>
  .editor {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 0.4rem;
  }
  .tools {
    position: sticky;
    z-index: 1;
    top: var(--ui-above, 0px);
    gap: 0.15rem;
    padding-block: 0.25rem;
    background: var(--bg);
  }
  .editor :global(.tiptap) {
    min-height: 24rem;
    padding: 0.9rem 1.1rem;
  }
  .editor :global(.tiptap img) {
    max-width: 100%;
    height: auto;
  }
  .editor :global(.ProseMirror-selectednode) {
    outline: var(--focus);
  }
</style>
