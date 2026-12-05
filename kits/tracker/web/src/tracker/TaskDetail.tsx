import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react";
import { api, leaf, type Change, type Task } from "./api";
import { byId, useCatalog } from "./catalog";
import { FieldEditor } from "./FieldValue";
import { fieldsFor, useFields } from "./fields";
import { useLive } from "./live";
import { usePrefs } from "./prefs";
import { go, href } from "./nav";
import { useNames } from "./people";
import { PersonPicker } from "./PersonPicker";
import { StatusLabel } from "./Status";
import { Progress } from "./Progress";
import { TaskLinks } from "./TaskLinks";
import { TypeBadge } from "./TaskList";

type Patch = Parameters<typeof api.update>[1];

export function TaskDetail({ taskKey }: { taskKey: string }) {
  const { types, statuses, projects, sizes } = useCatalog();
  const [task, setTask] = useState<Task | null>(null);
  const [parent, setParent] = useState<Task | null>(null);
  const [children, setChildren] = useState<Task[]>([]);
  const [history, setHistory] = useState<Change[]>([]);
  const [error, setError] = useState("");
  const [missing, setMissing] = useState(false);
  const typeOf = useMemo(() => byId(types), [types]);
  const statusOf = useMemo(() => byId(statuses), [statuses]);
  const projectOf = useMemo(() => byId(projects), [projects]);

  const load = useCallback(async () => {
    try {
      const t = await api.task(taskKey);
      if (t.key !== taskKey) window.history.replaceState(null, "", href({ name: "task", key: t.key })); // an old key
      const [kids, changes, up] = await Promise.all([
        api.query({ filter: leaf("parent", t.id), archived: t.archived }),
        api.history(t.id),
        t.parentId ? api.task(t.parentId).catch(() => null) : Promise.resolve(null),
      ]);
      setTask(t);
      setChildren(kids.sort((a, b) => a.created.localeCompare(b.created)));
      setHistory(changes);
      setParent(up);
      setError("");
    } catch (e) {
      const msg = (e as Error).message;
      if (/not found/i.test(msg)) setMissing(true);
      else setError(msg);
    }
  }, [taskKey]);
  useEffect(() => {
    void load();
  }, [load]);

  useLive(task ? [`task:${task.id}`] : [], () => void load(), () => void load());

  const allFields = useFields(task ? [task.projectId] : []);
  const [prefs, setPrefs] = usePrefs("detail", { showEmpty: false });

  const name = useNames(useMemo(() => (task ? [task.assigneeId, task.reporterId, ...history.map((h) => h.actor)].filter(Boolean) : []), [task, history]));

  if (missing) return <p>There's no task {taskKey}, or you can't see it.</p>;
  if (!task) return error ? <p role="alert">{error}</p> : <p className="muted">Loading…</p>;

  const patch = async (p: Patch) => {
    try {
      await api.update(task.id, p);
      await load();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const type = typeOf.get(task.typeId);

  return (
    <article className="tracker-detail">
      <nav className="muted">
        {parent ? (
          <>
            <a href={href({ name: "task", key: parent.key })}>{parent.key}</a> {parent.title} ›
          </>
        ) : (
          "Top level ›"
        )}{" "}
        {task.key}
        {task.archived && <strong> · archived</strong>}
        {task.blockers > 0 && <strong className="tracker-blocked"> · blocked by {task.blockers}</strong>}
      </nav>
      <Title task={task} onSave={(title) => patch({ title })} />
      {error && <p role="alert">{error}</p>}
      <div className="tracker-columns2">
        <div>
          <Description task={task} onSave={(description) => patch({ description })} />
          <section>
            <h2>
              Children <Progress task={task} />
            </h2>
            <ul className="tracker-children">
              {children.map((c) => (
                <li key={c.id}>
                  <TypeBadge id={c.typeId} name={typeOf.get(c.typeId)?.name} color={typeOf.get(c.typeId)?.color} />{" "}
                  <a href={href({ name: "task", key: c.key })}>{c.key}</a> {c.title}{" "}
                  <StatusLabel category={c.category} name={statusOf.get(c.statusId)?.name ?? ""} /> <Progress task={c} />
                </li>
              ))}
              {task.progress.hidden > 0 && <li className="muted">{task.progress.hidden} more in projects you can't see</li>}
            </ul>
            {!task.archived && <AddChild task={task} onAdded={load} />}
          </section>
          <TaskLinks task={task} editable={!task.archived} />
          <section>
            <h2>History</h2>
            <ol className="tracker-history">
              {history
                .slice()
                .reverse()
                .map((h) => (
                  <li key={h.seq}>
                    <span className="muted">{new Date(h.time).toLocaleString()}</span> {name(h.actor) || "system"} {describe(h, (id) => statusOf.get(id)?.name ?? typeOf.get(id)?.name ?? id, (id) => allFields.get(id)?.name)}
                  </li>
                ))}
            </ol>
          </section>
        </div>
        <aside className="tracker-fields">
          <label>
            Status
            <select value={task.statusId} onChange={(e) => patch({ statusId: e.target.value })}>
              {statuses.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </select>
          </label>
          <label>
            Type
            <select value={task.typeId} onChange={(e) => patch({ typeId: e.target.value })}>
              {types.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name}
                </option>
              ))}
            </select>
          </label>
          <div className="field">
            Assignee <PersonPicker value={task.assigneeId} label={name(task.assigneeId)} onPick={(assigneeId) => patch({ assigneeId })} />
          </div>
          {projectOf.get(task.projectId)?.estimates === "sizes" ? (
            <label>
              Size
              <select value={task.size} onChange={(e) => patch({ size: e.target.value })}>
                <option value="">–</option>
                {sizes.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.id} ({s.value})
                  </option>
                ))}
              </select>
            </label>
          ) : projectOf.get(task.projectId)?.estimates !== "none" ? (
            <label>
              Estimate
              <input
                type="number"
                min={0}
                step="any"
                defaultValue={task.estimate || ""}
                key={`est-${task.version}`}
                onBlur={(e) => Number(e.target.value || 0) !== task.estimate && patch({ estimate: Number(e.target.value || 0) })}
              />
            </label>
          ) : null}
          <label>
            Project
            <select value={task.projectId} onChange={(e) => patch({ projectId: e.target.value })}>
              {!projectOf.has(task.projectId) && <option value={task.projectId}>(hidden)</option>}
              {projects.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.key} · {p.name}
                </option>
              ))}
            </select>
          </label>
          <TaskFields
            task={task}
            fields={fieldsFor(allFields, task.projectId, task.typeId)}
            showEmpty={prefs.showEmpty}
            onShowEmpty={(showEmpty) => setPrefs({ ...prefs, showEmpty })}
            onSave={(id, values) => patch({ fields: { [id]: values } })}
          />
          <label>
            Parent
            <input
              defaultValue={parent?.key ?? ""}
              key={`parent-${task.version}`}
              placeholder="Key, or empty for top level"
              onBlur={(e) => e.target.value.trim().toUpperCase() !== (parent?.key ?? "") && patch({ parentId: e.target.value.trim() })}
            />
          </label>
          <div className="field muted">
            Reporter {name(task.reporterId)}
            <br />
            Created {new Date(task.created).toLocaleString()}
            {type?.planning && (
              <>
                <br />
                Shows in planning
              </>
            )}
          </div>
          <button
            type="button"
            onClick={async () => {
              const archived = !task.archived;
              if (archived && children.length > 0 && !window.confirm(`Archive ${task.key} and everything under it?`)) return;
              try {
                await api.archive(task.id, archived);
                if (archived) go({ name: "list" });
                else await load();
              } catch (e) {
                setError((e as Error).message);
              }
            }}
          >
            {task.archived ? "Restore" : "Archive"}
          </button>
        </aside>
      </div>
    </article>
  );
}

function describe(h: Change, label: (id: string) => string, fieldName: (id: string) => string | undefined): string {
  if (h.field.startsWith("field:")) {
    const what = fieldName(h.field.slice(6)) ?? "a field that's gone from this project";
    if (!h.new) return `cleared ${what}${h.old ? ` (was ${h.old})` : ""}`;
    return `set ${what} to ${h.new}`;
  }
  if (h.field === "link") {
    const [kind] = (h.new || h.old).split(":");
    return `${h.new ? "added" : "removed"} a link (${kind.replace("_", " ")})`;
  }
  switch (h.field) {
    case "created":
      return "created it";
    case "archived":
    case "restored":
      return h.field + " it";
    case "description":
      return "changed the description";
    default:
      if (h.field === "status" || h.field === "type") return `changed ${h.field} from ${label(h.old)} to ${label(h.new)}`;
      return `changed ${h.field}${h.old ? ` from ${h.old}` : ""}${h.new ? ` to ${h.new}` : ""}`;
  }
}

// TaskFields edits a task's custom fields. Empty ones hide unless the user
// asks to see them (a per-user choice).
function TaskFields(props: {
  task: Task;
  fields: ReturnType<typeof fieldsFor>;
  showEmpty: boolean;
  onShowEmpty: (show: boolean) => void;
  onSave: (id: string, values: string[]) => void;
}) {
  const { task, fields, showEmpty, onShowEmpty, onSave } = props;
  if (fields.length === 0) return null;
  const shown = fields.filter((f) => showEmpty || (task.fields?.[f.id]?.length ?? 0) > 0);
  const empty = fields.length - fields.filter((f) => (task.fields?.[f.id]?.length ?? 0) > 0).length;
  return (
    <div className="tracker-custom">
      {shown.map((f) => (
        <div key={f.id} className="field">
          {f.name} <FieldEditor field={f} values={task.fields?.[f.id] ?? []} onSave={(values) => onSave(f.id, values)} />
        </div>
      ))}
      {empty > 0 && (
        <button type="button" className="link" onClick={() => onShowEmpty(!showEmpty)}>
          {showEmpty ? "Hide empty fields" : `Show ${empty} empty field${empty === 1 ? "" : "s"}`}
        </button>
      )}
    </div>
  );
}

function Title({ task, onSave }: { task: Task; onSave: (title: string) => void }) {
  const [editing, setEditing] = useState(false);
  if (!editing) {
    return (
      <h1 className="tracker-title" onClick={() => setEditing(true)} title="Click to edit">
        {task.title}
      </h1>
    );
  }
  const done = (value: string) => {
    setEditing(false);
    if (value.trim() && value.trim() !== task.title) onSave(value.trim());
  };
  return (
    <input
      className="tracker-title"
      autoFocus
      defaultValue={task.title}
      onBlur={(e) => done(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === "Enter") done(e.currentTarget.value);
        if (e.key === "Escape") setEditing(false);
      }}
    />
  );
}

// Description shows the server-rendered markdown (sanitised there: no raw
// HTML, safe links only) and edits the markdown source.
function Description({ task, onSave }: { task: Task; onSave: (md: string) => Promise<void> }) {
  const [editing, setEditing] = useState(false);
  if (editing) {
    return (
      <form
        className="tracker-description"
        onSubmit={async (e: FormEvent<HTMLFormElement>) => {
          e.preventDefault();
          await onSave(String(new FormData(e.currentTarget).get("description")));
          setEditing(false);
        }}
      >
        <textarea name="description" autoFocus rows={12} defaultValue={task.description} placeholder="Markdown. Mention people with @[Name](user:id); task keys like BE-12 become links." />
        <button type="submit">Save</button>{" "}
        <button type="button" className="link" onClick={() => setEditing(false)}>
          Cancel
        </button>
      </form>
    );
  }
  return (
    <div className="tracker-description" onDoubleClick={() => setEditing(true)}>
      {task.descriptionHtml ? <div dangerouslySetInnerHTML={{ __html: task.descriptionHtml }} /> : <p className="muted">No description.</p>}
      <button type="button" className="link" onClick={() => setEditing(true)}>
        Edit description
      </button>
    </div>
  );
}

// AddChild creates a child; the type defaults to the next level down.
function AddChild({ task, onAdded }: { task: Task; onAdded: () => Promise<void> }) {
  const { types } = useCatalog();
  const level = types.find((t) => t.id === task.typeId)?.level ?? 0;
  const allowed = types.filter((t) => t.level >= level);
  const next = allowed.find((t) => t.level > level) ?? allowed[0];
  const [type, setType] = useState(next?.id ?? "");
  const [error, setError] = useState("");
  if (allowed.length === 0) return null;
  return (
    <form
      className="tracker-quick"
      onSubmit={async (e: FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        const form = e.currentTarget;
        const title = String(new FormData(form).get("title")).trim();
        if (!title) return;
        try {
          await api.create({ parentId: task.id, typeId: type, title });
          form.reset();
          setError("");
          await onAdded();
        } catch (err) {
          setError((err as Error).message);
        }
      }}
    >
      <select value={type} onChange={(e) => setType(e.target.value)} aria-label="Child's type">
        {allowed.map((t) => (
          <option key={t.id} value={t.id}>
            {t.name}
          </option>
        ))}
      </select>
      <input name="title" placeholder="Add a child: title, then Enter" aria-label="Child's title" />
      {error && <span role="alert">{error}</span>}
    </form>
  );
}
