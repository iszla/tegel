import { useCallback, useEffect, useState } from "react";
import { X } from "lucide-react";
import { api, leaf, type Task } from "./api";
import { Avatar, TypeIcon } from "./bits";
import { useCatalog } from "./catalog";
import { MarkdownInput } from "./MarkdownInput";
import { go, peekHref } from "./nav";
import { useNames } from "./people";
import { Picker, loadPeople, type Choice } from "./Picker";
import { projectColour } from "./Shell";
import { statusIcon } from "./Status";

// CreateTask is the new-task dialog (c, or the palette). The project and
// parent default from the page; Ctrl+Enter creates; "Create another"
// keeps the dialog open with the same project, type and parent.
export function CreateTask({ initialTitle = "", onClose }: { initialTitle?: string; onClose: () => void }) {
  const { projects, types, statuses, sizes } = useCatalog();
  const fromUrl = new URLSearchParams(window.location.search).get("project");
  const [project, setProject] = useState(projects.find((p) => p.id === fromUrl)?.id ?? projects[0]?.id ?? "");
  const [type, setType] = useState(types.find((t) => t.id === "task")?.id ?? types[0]?.id ?? "");
  const [parent, setParent] = useState<Task | null>(null);
  const [title, setTitle] = useState(initialTitle);
  const [description, setDescription] = useState("");
  const [status, setStatus] = useState("");
  const [assignee, setAssignee] = useState("");
  const [estimate, setEstimate] = useState("");
  const [labels, setLabels] = useState("");
  const [another, setAnother] = useState(false);
  const [open, setOpen] = useState<"" | "project" | "parent" | "status" | "assignee">("");
  const [error, setError] = useState("");
  const name = useNames(assignee ? [assignee] : []);
  const p = projects.find((x) => x.id === project);
  const scheme = p?.estimates ?? "points";
  const st = statuses.find((s) => s.id === status) ?? statuses.find((s) => s.category === "todo");

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && !open && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  const loadParents = useCallback(
    async (q: string): Promise<Choice[]> => {
      const level = types.find((t) => t.id === type)?.level ?? 9;
      const above = types.filter((t) => t.level <= level && t.level < 4).map((t) => t.id);
      const filter = q.trim() ? { op: "and" as const, children: [leaf("text", q), leaf("type", ...above)] } : leaf("type", ...above);
      const found = await api.query({ filter, limit: 20 });
      return [
        { id: "", label: "No parent" },
        ...found.map((t) => ({ id: JSON.stringify(t), label: `${t.key} ${t.title}`, icon: <TypeIcon type={types.find((x) => x.id === t.typeId)} /> })),
      ];
    },
    [types, type],
  );

  const create = async () => {
    if (!title.trim()) return setError("A task needs a title.");
    try {
      const t = await api.create({
        projectId: project,
        typeId: type,
        parentId: parent?.id,
        title: title.trim(),
        description: description || undefined,
        statusId: status || undefined,
        assigneeId: assignee || undefined,
        estimate: scheme === "points" && estimate ? Number(estimate) : undefined,
        size: scheme === "sizes" && estimate ? estimate : undefined,
      });
      const ls = labels.split(/[\s,]+/).filter(Boolean);
      if (ls.length) await api.setLabels(t.id, ls);
      if (another) {
        setTitle("");
        setDescription("");
        setError("");
      } else {
        onClose();
        go(peekHref(t.key));
      }
    } catch (e) {
      setError((e as Error).message);
    }
  };

  return (
    <div className="overlay" onClick={onClose}>
      <form
        className="dialog create"
        aria-label="New task"
        onClick={(e) => e.stopPropagation()}
        onSubmit={(e) => (e.preventDefault(), void create())}
        onKeyDown={(e) => e.key === "Enter" && (e.ctrlKey || e.metaKey) && (e.preventDefault(), void create())}
      >
        <div className="create-head">
          <span className="pick">
            <button type="button" className="chip" onClick={() => setOpen(open === "project" ? "" : "project")}>
              <span className="k">Project</span>
              <span className="proj" style={{ background: projectColour(project) }}>
                {p?.key.slice(0, 3)}
              </span>
              {p?.name}
            </button>
            {open === "project" && (
              <Picker
                choices={projects.map((x) => ({ id: x.id, label: `${x.key} · ${x.name}` }))}
                onClose={() => setOpen("")}
                onPick={(id) => (setProject(id), setOpen(""))}
              />
            )}
          </span>
          <div className="seg" role="radiogroup" aria-label="Type">
            {types.map((t) => (
              <button key={t.id} type="button" role="radio" aria-checked={type === t.id} className={type === t.id ? "on" : ""} onClick={() => setType(t.id)}>
                <TypeIcon type={t} />
                {t.name}
              </button>
            ))}
          </div>
          <span className="pick">
            <button type="button" className="chip" onClick={() => setOpen(open === "parent" ? "" : "parent")}>
              <span className="k">Parent</span>
              {parent ? (
                <>
                  <TypeIcon type={types.find((x) => x.id === parent.typeId)} />
                  {parent.key} {parent.title}
                </>
              ) : (
                "None"
              )}
            </button>
            {open === "parent" && (
              <Picker
                choices={[]}
                load={loadParents}
                onClose={() => setOpen("")}
                onPick={(v) => (setParent(v ? (JSON.parse(v) as Task) : null), setOpen(""))}
              />
            )}
          </span>
          <button type="button" className="btn btn-ghost btn-icon" aria-label="Close" style={{ marginLeft: "auto" }} onClick={onClose}>
            <X className="ic" />
          </button>
        </div>
        <div className="create-body">
          <input className="create-title" autoFocus aria-label="Title" placeholder="Title" value={title} onChange={(e) => setTitle(e.target.value)} />
          <MarkdownInput value={description} onChange={setDescription} rows={6} placeholder="Description (markdown; @ mentions someone)" />
        </div>
        <div className="create-chips">
          <span className="pick">
            <button type="button" className="chip" onClick={() => setOpen(open === "status" ? "" : "status")}>
              <span className={`st ${statusIcon(st?.category ?? "todo")}`} />
              {st?.name}
            </button>
            {open === "status" && (
              <Picker
                up
                choices={statuses.map((s) => ({ id: s.id, label: s.name, icon: <span className={`st ${statusIcon(s.category)}`} /> }))}
                onClose={() => setOpen("")}
                onPick={(id) => (setStatus(id), setOpen(""))}
              />
            )}
          </span>
          <span className="pick">
            <button type="button" className="chip" onClick={() => setOpen(open === "assignee" ? "" : "assignee")}>
              <Avatar id={assignee} name={name(assignee)} />
              {assignee ? name(assignee) : "Assignee"}
            </button>
            {open === "assignee" && <Picker up choices={[]} load={loadPeople} onClose={() => setOpen("")} onPick={(id) => (setAssignee(id), setOpen(""))} />}
          </span>
          {scheme === "points" && (
            <input
              className="chip chip-input"
              type="number"
              min={0}
              step="any"
              placeholder="Estimate"
              aria-label="Estimate"
              value={estimate}
              onChange={(e) => setEstimate(e.target.value)}
            />
          )}
          {scheme === "sizes" && (
            <select className="chip" aria-label="Size" value={estimate} onChange={(e) => setEstimate(e.target.value)}>
              <option value="">Size</option>
              {sizes.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.id}
                </option>
              ))}
            </select>
          )}
          <input
            className="chip chip-input"
            placeholder="Labels"
            aria-label="Labels, separated by spaces"
            value={labels}
            onChange={(e) => setLabels(e.target.value)}
          />
        </div>
        {error && (
          <p role="alert" className="form-error" style={{ padding: "0 18px" }}>
            {error}
          </p>
        )}
        <div className="create-foot">
          <label className="check muted">
            <input type="checkbox" checked={another} onChange={(e) => setAnother(e.target.checked)} /> Create another
          </label>
          <div className="actions">
            <button type="button" className="btn" onClick={onClose}>
              Cancel
            </button>
            <button type="submit" className="btn btn-primary">
              Create {types.find((t) => t.id === type)?.name.toLowerCase() ?? "task"}
              <span className="kbd">Ctrl ↵</span>
            </button>
          </div>
        </div>
      </form>
    </div>
  );
}

export const shortcutGroups: { title: string; keys: [string, string[]][] }[] = [
  {
    title: "Go to",
    keys: [
      ["Command palette", ["Ctrl", "K"]],
      ["Home", ["G", "H"]],
      ["Inbox", ["G", "I"]],
      ["Task list", ["G", "L"]],
      ["Boards", ["G", "B"]],
      ["Planning", ["G", "P"]],
      ["Roadmap", ["G", "R"]],
      ["My week", ["G", "W"]],
      ["This list", ["?"]],
    ],
  },
  {
    title: "Lists and boards",
    keys: [
      ["Next, previous", ["J", "K"]],
      ["Open task", ["Enter"]],
      ["Select", ["X"]],
      ["Close panel, clear", ["Esc"]],
    ],
  },
  {
    title: "On tasks",
    keys: [
      ["Create task", ["C"]],
      ["Status", ["S"]],
      ["Assignee", ["A"]],
      ["Send a comment", ["Ctrl", "Enter"]],
    ],
  },
];

// Shortcuts is the keyboard sheet (?).
export function Shortcuts({ onClose }: { onClose: () => void }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => (e.key === "Escape" || e.key === "?") && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);
  return (
    <div className="overlay" onClick={onClose}>
      <div className="dialog" role="dialog" aria-label="Keyboard shortcuts" style={{ maxWidth: 880 }} onClick={(e) => e.stopPropagation()}>
        <div className="create-head">
          <h2 style={{ fontSize: 16, fontWeight: 650 }}>Keyboard shortcuts</h2>
          <span className="muted" style={{ fontSize: 13 }}>
            Single keys act on the focused task, or on every selected one
          </span>
          <span className="kbd" style={{ marginLeft: "auto" }}>
            Esc
          </span>
        </div>
        <div className="keys">
          {shortcutGroups.map((g) => (
            <div key={g.title}>
              <div className="keys-title">{g.title}</div>
              {g.keys.map(([what, ks]) => (
                <div key={what} className="keys-row">
                  <span>{what}</span>
                  <span className="keys-k">
                    {ks.map((k) => (
                      <span key={k} className="kbd">
                        {k}
                      </span>
                    ))}
                  </span>
                </div>
              ))}
            </div>
          ))}
        </div>
        <div className="pal-foot">
          In the inbox, <span className="kbd">E</span> marks read.
        </div>
      </div>
    </div>
  );
}
