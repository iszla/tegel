import { useCallback, useEffect, useState } from "react";
import type { MessageDescriptor } from "@lingui/core";
import { msg } from "@lingui/core/macro";
import { Trans, useLingui } from "@lingui/react/macro";
import { X } from "lucide-react";
import { api, leaf, type Task } from "./api";
import { Avatar, TypeIcon } from "./bits";
import { Tracker, useCatalog } from "./catalog";
import { MarkdownInput } from "./MarkdownInput";
import { openTask } from "./nav";
import { useNames } from "./people";
import { Picker, loadPeople, type Choice } from "./Picker";
import { projectColour } from "./colours";
import { statusIcon } from "./Status";

// NewTask is CreateTask for the workspace's New button.
export const NewTask = ({ onClose }: { onClose: () => void }) => (
  <Tracker>
    <CreateTask onClose={onClose} />
  </Tracker>
);

// CreateTask is the new-task dialog (c, or New). The project and
// parent default from the page; Ctrl+Enter creates; "Create another"
// keeps the dialog open with the same project, type and parent.
export function CreateTask({ onClose }: { onClose: () => void }) {
  const { t } = useLingui();
  const { projects, types, statuses, sizes } = useCatalog();
  const fromUrl = new URLSearchParams(window.location.search).get("project");
  const [project, setProject] = useState(projects.find((p) => p.id === fromUrl)?.id ?? projects[0]?.id ?? "");
  const [type, setType] = useState(types.find((x) => x.id === "task")?.id ?? types[0]?.id ?? "");
  const [parent, setParent] = useState<Task | null>(null);
  const [title, setTitle] = useState("");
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
      const level = types.find((x) => x.id === type)?.level ?? 9;
      const above = types.filter((x) => x.level <= level && x.level < 4).map((x) => x.id);
      const filter = q.trim() ? { op: "and" as const, children: [leaf("text", q), leaf("type", ...above)] } : leaf("type", ...above);
      const found = await api.query({ filter, limit: 20 });
      return [
        ...(q.trim() ? [] : [{ id: "", label: t`No parent` }]),
        ...found.map((it) => ({ id: JSON.stringify(it), label: `${it.key} ${it.title}`, icon: <TypeIcon type={types.find((x) => x.id === it.typeId)} /> })),
      ];
    },
    [types, type],
  );

  const create = async () => {
    if (!title.trim()) return setError(t`A task needs a title.`);
    try {
      const x = await api.create({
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
      if (ls.length) await api.setLabels(x.id, ls);
      if (another) {
        setTitle("");
        setDescription("");
        setError("");
      } else {
        onClose();
        openTask(x.key);
      }
    } catch (e) {
      setError((e as Error).message);
    }
  };

  return (
    <div className="overlay" onClick={onClose}>
      <form
        className="dialog create"
        aria-label={t`New task`}
        onClick={(e) => e.stopPropagation()}
        onSubmit={(e) => (e.preventDefault(), void create())}
        onKeyDown={(e) => e.key === "Enter" && (e.ctrlKey || e.metaKey) && (e.preventDefault(), void create())}
      >
        <div className="create-head">
          <span className="pick">
            <button type="button" className="chip" onClick={() => setOpen(open === "project" ? "" : "project")}>
              <span className="k">
                <Trans>Project</Trans>
              </span>
              <span className="proj" style={{ background: projectColour(project) }}>
                {p?.key.slice(0, 2)}
              </span>
              {p?.name}
            </button>
            {open === "project" && (
              <Picker choices={projects.map((x) => ({ id: x.id, label: `${x.key} · ${x.name}` }))} onClose={() => setOpen("")} onPick={(id) => (setProject(id), setOpen(""))} />
            )}
          </span>
          <div className="seg" role="radiogroup" aria-label={t`Type`}>
            {types.map((x) => (
              <button key={x.id} type="button" role="radio" aria-checked={type === x.id} className={type === x.id ? "on" : ""} onClick={() => setType(x.id)}>
                <TypeIcon type={x} />
                {x.name}
              </button>
            ))}
          </div>
          <span className="pick">
            <button type="button" className="chip" onClick={() => setOpen(open === "parent" ? "" : "parent")}>
              <span className="k">
                <Trans>Parent</Trans>
              </span>
              {parent ? (
                <>
                  <TypeIcon type={types.find((x) => x.id === parent.typeId)} />
                  {parent.key} {parent.title}
                </>
              ) : (
                t`None`
              )}
            </button>
            {open === "parent" && (
              <Picker choices={[]} load={loadParents} onClose={() => setOpen("")} onPick={(v) => (setParent(v ? (JSON.parse(v) as Task) : null), setOpen(""))} />
            )}
          </span>
          <button type="button" className="btn btn-ghost btn-icon" aria-label={t`Close`} style={{ marginLeft: "auto" }} onClick={onClose}>
            <X className="ic" />
          </button>
        </div>
        <div className="create-body">
          <input className="create-title" autoFocus aria-label={t`Title`} placeholder={t`Title`} value={title} onChange={(e) => setTitle(e.target.value)} />
          <MarkdownInput value={description} onChange={setDescription} rows={6} placeholder={t`Description (markdown; @ mentions someone)`} />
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
              {assignee ? name(assignee) : t`Assignee`}
            </button>
            {open === "assignee" && <Picker up choices={[]} load={loadPeople} onClose={() => setOpen("")} onPick={(id) => (setAssignee(id), setOpen(""))} />}
          </span>
          {scheme === "points" && (
            <input
              className="chip chip-input"
              type="number"
              min={0}
              step="any"
              placeholder={t`Estimate`}
              aria-label={t`Estimate`}
              value={estimate}
              onChange={(e) => setEstimate(e.target.value)}
            />
          )}
          {scheme === "sizes" && (
            <select className="chip" aria-label={t`Size`} value={estimate} onChange={(e) => setEstimate(e.target.value)}>
              <option value="">
                <Trans>Size</Trans>
              </option>
              {sizes.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.id}
                </option>
              ))}
            </select>
          )}
          <input className="chip chip-input" placeholder={t`Labels`} aria-label={t`Labels, separated by spaces`} value={labels} onChange={(e) => setLabels(e.target.value)} />
        </div>
        {error && (
          <p role="alert" className="form-error" style={{ padding: "0 18px" }}>
            {error}
          </p>
        )}
        <div className="create-foot">
          <label className="check muted">
            <input type="checkbox" checked={another} onChange={(e) => setAnother(e.target.checked)} /> <Trans>Create another</Trans>
          </label>
          <div className="actions">
            <button type="button" className="btn" onClick={onClose}>
              <Trans>Cancel</Trans>
            </button>
            <button type="submit" className="btn btn-primary">
              <Trans>Create task</Trans>
              <span className="kbd">Ctrl ↵</span>
            </button>
          </div>
        </div>
      </form>
    </div>
  );
}

const shortcutGroups: { title: MessageDescriptor; keys: [MessageDescriptor, string[]][] }[] = [
  {
    title: msg`Go to`,
    keys: [
      [msg`Search`, ["Ctrl", "K"]],
      [msg`Home`, ["G", "H"]],
      [msg`Tasks`, ["G", "L"]],
      [msg`Boards`, ["G", "B"]],
      [msg`Planning`, ["G", "P"]],
      [msg`Roadmap`, ["G", "R"]],
      [msg`My week`, ["G", "W"]],
      [msg`This list`, ["?"]],
    ],
  },
  {
    title: msg`Lists and boards`,
    keys: [
      [msg`Next, previous`, ["J", "K"]],
      [msg`Open task`, ["Enter"]],
      [msg`Select`, ["X"]],
      [msg`Close panel, clear`, ["Esc"]],
    ],
  },
  {
    title: msg`On tasks`,
    keys: [
      [msg`Create task`, ["C"]],
      [msg`Status`, ["S"]],
      [msg`Assignee`, ["A"]],
      [msg`Send a comment`, ["Ctrl", "Enter"]],
    ],
  },
];

// Shortcuts is the keyboard sheet (?).
export function Shortcuts({ onClose }: { onClose: () => void }) {
  const { t } = useLingui();
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => (e.key === "Escape" || e.key === "?") && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);
  return (
    <div className="overlay" onClick={onClose}>
      <div className="dialog" role="dialog" aria-label={t`Keyboard shortcuts`} style={{ maxWidth: 880 }} onClick={(e) => e.stopPropagation()}>
        <div className="create-head">
          <h2 style={{ fontSize: 16, fontWeight: 650 }}>
            <Trans>Keyboard shortcuts</Trans>
          </h2>
          <span className="muted" style={{ fontSize: 13 }}>
            <Trans>Single keys act on the focused task, or on every selected one</Trans>
          </span>
          <span className="kbd" style={{ marginLeft: "auto" }}>
            Esc
          </span>
        </div>
        <div className="keys">
          {shortcutGroups.map((g) => (
            <div key={g.title.id}>
              <div className="keys-title">{t(g.title)}</div>
              {g.keys.map(([what, ks]) => (
                <div key={what.id} className="keys-row">
                  <span>{t(what)}</span>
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
      </div>
    </div>
  );
}
