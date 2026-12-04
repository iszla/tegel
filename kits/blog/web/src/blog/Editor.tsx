import { useEffect, useRef, useState, type FormEvent } from "react";
import { EditorContent, useEditor, useEditorState, type Editor as TipTap } from "@tiptap/react";
import StarterKit from "@tiptap/starter-kit";
import Image from "@tiptap/extension-image";
import { api, type Draft, type Me, type Post } from "./api";

const empty = { type: "doc", content: [{ type: "paragraph" }] };

type Props = { id?: string; me: Me; onClose: () => void; onSaved: (id: string) => void };

// Editor writes one post: title, summary, slug, tags and the body in TipTap.
// The server stores TipTap's JSON and renders it to HTML when publishing.
export function Editor({ id, me, onClose, onSaved }: Props) {
  const [post, setPost] = useState<Post | null>(null);
  const [status, setStatus] = useState("");
  const [busy, setBusy] = useState(false);
  const editor = useEditor({
    extensions: [StarterKit.configure({ link: { openOnClick: false } }), Image],
    content: empty,
  });

  useEffect(() => {
    if (!id || !editor) return;
    api.get(id).then(
      (p) => {
        setPost(p);
        editor.commands.setContent(p.body);
      },
      (err: Error) => setStatus(err.message),
    );
  }, [id, editor]);

  async function run(what: string, fn: () => Promise<unknown>) {
    setBusy(true);
    setStatus("");
    try {
      await fn();
      setStatus(what);
    } catch (err) {
      setStatus((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  function draft(form: HTMLFormElement): Draft {
    const f = new FormData(form);
    return {
      title: String(f.get("title")),
      summary: String(f.get("summary") || ""),
      slug: String(f.get("slug") || ""),
      tags: String(f.get("tags") || "")
        .split(",")
        .map((t) => t.trim())
        .filter(Boolean),
      body: (editor?.getJSON() ?? empty) as Draft["body"],
    };
  }

  function save(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const d = draft(e.currentTarget);
    void run("Saved.", async () => {
      const saved = post ? await api.update(post.id, d) : await api.create(d);
      setPost(saved);
      if (!post) onSaved(saved.id);
    });
  }

  const editorRole = me.role === "editor";
  const locked = !editorRole && post?.state === "published";
  return (
    <form className="blog-editor" onSubmit={save}>
      <p>
        <button type="button" className="link" onClick={onClose}>
          ← All posts
        </button>
        {post && (
          <>
            {" "}
            · {post.state}
            {post.publishAt && post.state !== "draft" && ` (${new Date(post.publishAt).toLocaleString()})`}
            {post.state === "published" && (
              <>
                {" "}
                · <a href={post.url}>View</a>
              </>
            )}
          </>
        )}
      </p>
      {locked && <p role="status">Published: only an editor can change it now.</p>}
      <fieldset disabled={busy || locked}>
        <label>
          Title <input name="title" required maxLength={200} defaultValue={post?.title} key={`t${post?.id}`} />
        </label>
        <label>
          Summary <textarea name="summary" maxLength={500} rows={2} defaultValue={post?.summary} key={`s${post?.id}`} />
        </label>
        <label>
          Slug <input name="slug" pattern="[a-z0-9]+(-[a-z0-9]+)*" placeholder="from the title" defaultValue={post?.slug} key={`u${post?.id}`} />
        </label>
        <label>
          Tags <input name="tags" placeholder="news, go" defaultValue={post?.tags?.join(", ")} key={`g${post?.id}`} />
        </label>
        {editor && <Toolbar editor={editor} onError={setStatus} />}
        <EditorContent editor={editor} className="blog-body-editor" />
        <p>
          <button type="submit">Save</button>{" "}
          {post && (
            <button type="button" onClick={() => void run("Preview opened.", async () => window.open((await api.preview(post.id)).url, "_blank"))}>
              Preview
            </button>
          )}
        </p>
      </fieldset>
      {post && editorRole && <Publish post={post} busy={busy} run={run} setPost={setPost} />}
      {post && (editorRole || post.state !== "published") && (
        <p>
          <button
            type="button"
            className="danger"
            disabled={busy}
            onClick={() => {
              if (window.confirm(`Delete “${post.title}”? This can't be undone.`)) void run("Deleted.", async () => (await api.remove(post.id), onClose()));
            }}
          >
            Delete post
          </button>
        </p>
      )}
      <p role="status" aria-live="polite">
        {status}
      </p>
    </form>
  );
}

type PublishProps = {
  post: Post;
  busy: boolean;
  run: (what: string, fn: () => Promise<unknown>) => Promise<void>;
  setPost: (p: Post) => void;
};

function Publish({ post, busy, run, setPost }: PublishProps) {
  const [at, setAt] = useState("");
  return (
    <fieldset disabled={busy} className="blog-publish">
      <legend>Publish</legend>
      <label>
        Later (optional) <input type="datetime-local" value={at} onChange={(e) => setAt(e.target.value)} />
      </label>{" "}
      <button
        type="button"
        onClick={() => void run(at ? "Scheduled." : "Published.", async () => setPost(await api.publish(post.id, at ? new Date(at).toISOString() : undefined)))}
      >
        {at ? "Schedule" : "Publish now"}
      </button>{" "}
      {post.state !== "draft" && post.state !== "unpublished" && (
        <button type="button" onClick={() => void run("Unpublished.", async () => setPost(await api.unpublish(post.id)))}>
          Unpublish
        </button>
      )}
    </fieldset>
  );
}

function Toolbar({ editor, onError }: { editor: TipTap; onError: (msg: string) => void }) {
  const file = useRef<HTMLInputElement>(null);
  const s = useEditorState({
    editor,
    selector: ({ editor: e }) => ({
      bold: e.isActive("bold"),
      italic: e.isActive("italic"),
      h2: e.isActive("heading", { level: 2 }),
      h3: e.isActive("heading", { level: 3 }),
      bullet: e.isActive("bulletList"),
      ordered: e.isActive("orderedList"),
      quote: e.isActive("blockquote"),
      code: e.isActive("codeBlock"),
      link: e.isActive("link"),
    }),
  });
  const chain = () => editor.chain().focus();
  const button = (label: string, active: boolean, run: () => void) => (
    <button type="button" aria-pressed={active} onClick={run}>
      {label}
    </button>
  );

  function link() {
    if (s.link) {
      chain().unsetLink().run();
      return;
    }
    const href = window.prompt("Link to (https://… or /path)");
    if (href) chain().setLink({ href }).run();
  }

  async function upload(f: File | undefined) {
    if (!f) return;
    try {
      const img = await api.upload(f);
      chain().setImage({ src: img.url, alt: window.prompt("Describe the image for people who can't see it") ?? "" }).run();
    } catch (err) {
      onError((err as Error).message);
    }
  }

  return (
    <div role="toolbar" aria-label="Formatting" className="blog-toolbar">
      {button("Bold", s.bold, () => chain().toggleBold().run())}
      {button("Italic", s.italic, () => chain().toggleItalic().run())}
      {button("Heading", s.h2, () => chain().toggleHeading({ level: 2 }).run())}
      {button("Subheading", s.h3, () => chain().toggleHeading({ level: 3 }).run())}
      {button("List", s.bullet, () => chain().toggleBulletList().run())}
      {button("Numbered", s.ordered, () => chain().toggleOrderedList().run())}
      {button("Quote", s.quote, () => chain().toggleBlockquote().run())}
      {button("Code", s.code, () => chain().toggleCodeBlock().run())}
      {button("Link", s.link, link)}
      <button type="button" onClick={() => file.current?.click()}>
        Image
      </button>
      <input ref={file} type="file" accept="image/jpeg,image/png" hidden onChange={(e) => void upload(e.target.files?.[0])} />
    </div>
  );
}
