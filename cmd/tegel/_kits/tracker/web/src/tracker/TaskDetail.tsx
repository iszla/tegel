import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { Archive, ArchiveRestore, Eye, EyeOff, Plus, Search } from "lucide-react";
import { api, categoryLabel, leaf, type Change, type Comment, type Task } from "./api";
import { Avatar, Progress, State, TypeIcon } from "./bits";
import { byId, useCatalog } from "./catalog";
import { FieldEditor } from "./FieldValue";
import { fieldsFor, useFields } from "./fields";
import { useLive } from "./live";
import { go, href } from "./nav";
import { useNames } from "./people";
import { Picker, loadPeople, type Choice } from "./Picker";
import { usePrefs } from "./prefs";
import { projectColour } from "./Shell";
import { StatusLabel, statusIcon } from "./Status";
import { PeriodRail, usePeriods } from "./Planning";
import { LoggedRail } from "./Week";
import { RemoteLinks, TaskLinks } from "./TaskLinks";
import { Attachments } from "./Attachments";
import { MarkdownInput } from "./MarkdownInput";

type Patch = Parameters<typeof api.update>[1];

// TaskDetail is a task on its own page (mode "page", with the properties
// rail on the right) or in the panel over the list or board (mode
// "panel", the rail on top showing the main properties only).
export function TaskDetail({ taskKey, mode = "page" }: { taskKey: string; mode?: "page" | "panel" }) {
  const { types, statuses, projects, me } = useCatalog();
  const [task, setTask] = useState<Task | null>(null);
  const [ancestors, setAncestors] = useState<Task[]>([]);
  const [children, setChildren] = useState<Task[]>([]);
  const [history, setHistory] = useState<Change[]>([]);
  const [comments, setComments] = useState<Comment[]>([]);
  const [watchers, setWatchers] = useState<string[]>([]);
  const [error, setError] = useState("");
  const [missing, setMissing] = useState(false);
  const typeOf = useMemo(() => byId(types), [types]);
  const statusOf = useMemo(() => byId(statuses), [statuses]);
  const periods = usePeriods();
  const projectOf = useMemo(() => byId(projects), [projects]);

  const loadComments = useCallback(async (id: string) => {
    const [c, w] = await Promise.all([api.comments(id), api.watchers(id)]);
    setComments(c);
    setWatchers(w.watchers ?? []);
  }, []);

  const load = useCallback(async () => {
    try {
      const t = await api.task(taskKey);
      if (t.key !== taskKey && mode === "page") window.history.replaceState(null, "", href({ name: "task", key: t.key })); // an old key
      const [kids, changes, up] = await Promise.all([api.query({ filter: leaf("parent", t.id), archived: t.archived }), api.history(t.id), ancestorsOf(t)]);
      await loadComments(t.id);
      setTask(t);
      setChildren(kids.sort((a, b) => a.created.localeCompare(b.created)));
      setHistory(changes);
      setAncestors(up);
      setError("");
    } catch (e) {
      const msg = (e as Error).message;
      if (/not found/i.test(msg)) setMissing(true);
      else setError(msg);
    }
  }, [taskKey, mode, loadComments]);
  useEffect(() => {
    void load();
  }, [load]);

  useLive(
    task ? [`task:${task.id}`, `comments:${task.id}`] : [],
    (e) => (e.topic.startsWith("comments:") && task ? void loadComments(task.id) : void load()),
    () => void load(),
  );

  const allFields = useFields(task ? [task.projectId] : []);
  const people = useMemo(
    () =>
      task
        ? [
            task.assigneeId,
            task.reporterId,
            ...history.flatMap((h) => (h.field === "assignee" ? [h.actor, h.old, h.new] : [h.actor])),
            ...comments.map((c) => c.author),
            ...watchers,
          ].filter(Boolean)
        : [],
    [task, history, comments, watchers],
  );
  const name = useNames(people);

  if (missing)
    return (
      <State
        icon={<Search className="ic" />}
        title={`${taskKey} doesn't exist`}
        actions={
          <a className="btn btn-primary" href={href({ name: "home" })}>
            Go home
          </a>
        }
      >
        It may have been deleted, or the key is mistyped. Tasks you aren't allowed to see also show this page.
      </State>
    );
  if (!task) return error ? <p role="alert">{error}</p> : <p className="muted">Loading…</p>;

  const patch = async (p: Patch) => {
    try {
      setTask(await api.update(task.id, p));
      setError("");
      await load();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const run = async (fn: () => Promise<unknown>) => {
    try {
      await fn();
      setError("");
      await load();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const editable = !task.archived;
  const project = projectOf.get(task.projectId);
  const watching = watchers.includes(me.id);
  const doneKids = children.filter((c) => c.category === "done").length;

  return (
    <article className={`td td-${mode}`}>
      <div className="td-crumbs">
        {ancestors.map((a) => (
          <span key={a.id} style={{ display: "contents" }}>
            <TypeIcon type={typeOf.get(a.typeId)} />
            <a href={href({ name: "task", key: a.key })}>
              {a.key} {a.title}
            </a>
            <span aria-hidden="true">›</span>
          </span>
        ))}
        <span className="key">{task.key}</span>
        {task.archived && <span className="tag">archived</span>}
        {task.blockers > 0 && <span className="hint-blocked">blocked by {task.blockers}</span>}
      </div>
      <Title task={task} editable={editable} onSave={(title) => patch({ title })} />
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      <div className="td-body">
        <div>
          <Description task={task} editable={editable} onSave={(description) => patch({ description })} />

          <div className="block-head">
            <h3>Children</h3>
            <span className="n">{children.length > 0 ? `${doneKids} of ${children.length} done` : "none"}</span>
            <Progress task={task} />
          </div>
          {(children.length > 0 || task.progress.hidden > 0) && (
            <div className="list">
              {children.map((c) => (
                <a key={c.id} className="row" href={href({ name: "task", key: c.key })}>
                  <span className={`st ${statusIcon(c.category)}`} title={statusOf.get(c.statusId)?.name} />
                  <TypeIcon type={typeOf.get(c.typeId)} />
                  <span className="key">{c.key}</span>
                  <span className="title" style={c.category === "done" ? { color: "var(--muted)" } : undefined}>
                    {c.title}
                  </span>
                  <Progress task={c} />
                  <Avatar id={c.assigneeId} name={name(c.assigneeId)} />
                </a>
              ))}
              {task.progress.hidden > 0 && <div className="row muted">{task.progress.hidden} more in projects you can't see</div>}
            </div>
          )}
          {editable && <AddChild task={task} onAdded={load} />}

          <TaskLinks task={task} editable={editable} />
          <RemoteLinks task={task} editable={editable} />
          <Attachments task={task} editable={editable} version={history.length} />

          <Activity
            task={task}
            comments={comments}
            history={history}
            name={name}
            me={me.id}
            editable={editable}
            label={(id) => statusOf.get(id)?.name ?? typeOf.get(id)?.name ?? periods.find((p) => p.id === id)?.name ?? id}
            fieldName={(id) => allFields.get(id)?.name}
            run={run}
          />
        </div>

        <aside className="td-rail" aria-label="Properties">
          <div className="rail">
            <span className="label">Status</span>
            <PickVal
              editable={editable}
              choices={statuses.map((s) => ({
                id: s.id,
                label: s.name,
                icon: <span className={`st ${statusIcon(s.category)}`} />,
                hint: categoryLabel[s.category],
              }))}
              onPick={(statusId) => patch({ statusId })}
            >
              <StatusLabel category={task.category} name={statusOf.get(task.statusId)?.name ?? ""} />
            </PickVal>
            <span className="label">Assignee</span>
            <PickVal editable={editable} load={loadPeople} onPick={(assigneeId) => patch({ assigneeId })}>
              <Avatar id={task.assigneeId} name={name(task.assigneeId)} />
              {task.assigneeId ? name(task.assigneeId) : <span className="muted">Nobody</span>}
            </PickVal>
            <Estimate task={task} editable={editable} onSave={patch} />
            <span className="label">Labels</span>
            <Labels task={task} editable={editable} onSave={(labels) => run(() => api.setLabels(task.id, labels))} />
            <PeriodRail task={task} editable={editable} onSave={patch} />
            <LoggedRail task={task} />

            <span className="label rail-more">Type</span>
            <PickVal
              editable={editable}
              more
              choices={types.map((t) => ({ id: t.id, label: t.name, icon: <TypeIcon type={t} /> }))}
              onPick={(typeId) => patch({ typeId })}
            >
              <TypeIcon type={typeOf.get(task.typeId)} />
              {typeOf.get(task.typeId)?.name}
            </PickVal>
            <span className="label rail-more">Parent</span>
            <ParentVal task={task} parent={ancestors[ancestors.length - 1]} editable={editable} onSave={(parentId) => patch({ parentId })} />
            <span className="label rail-more">Project</span>
            <PickVal
              editable={editable}
              more
              choices={projects.map((p) => ({ id: p.id, label: `${p.key} · ${p.name}` }))}
              onPick={(projectId) => patch({ projectId })}
            >
              <span className="proj" style={{ background: projectColour(task.projectId) }}>
                {project?.key.slice(0, 3) ?? "?"}
              </span>
              {project?.name ?? "(hidden)"}
            </PickVal>

            <CustomFields
              task={task}
              fields={fieldsFor(allFields, task.projectId, task.typeId)}
              editable={editable}
              onSave={(id, values) => patch({ fields: { [id]: values } })}
            />

            <span className="rail-group rail-more">People and time</span>
            <span className="label rail-more">Reporter</span>
            <span className="val rail-more">
              <Avatar id={task.reporterId} name={name(task.reporterId)} />
              {name(task.reporterId)}
            </span>
            <span className="label rail-more">Watchers</span>
            <span className="val rail-more">
              <span className="stack">
                {watchers.map((w) => (
                  <Avatar key={w} id={w} name={name(w)} />
                ))}
              </span>
              <button type="button" className="btn btn-ghost" style={{ height: 24, padding: "0 6px" }} onClick={() => run(() => api.watch(task.id, !watching))}>
                {watching ? <EyeOff className="ic" /> : <Eye className="ic" />}
                {watching ? "Stop watching" : "Watch"}
              </button>
            </span>
            <span className="label rail-more">Created</span>
            <span className="val rail-more muted">
              {new Date(task.created).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" })}
            </span>
          </div>
          {mode === "panel" ? (
            <a href={href({ name: "task", key: task.key })} className="rail-link">
              All properties on the full page
            </a>
          ) : (
            <button
              type="button"
              className="btn btn-ghost"
              style={{ marginTop: 12 }}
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
              {task.archived ? <ArchiveRestore className="ic" /> : <Archive className="ic" />}
              {task.archived ? "Restore" : "Archive"}
            </button>
          )}
        </aside>
      </div>
    </article>
  );
}

// ancestorsOf loads a task's ancestors, top first, as far as the caller
// can see them.
async function ancestorsOf(t: Task): Promise<Task[]> {
  const out: Task[] = [];
  let id = t.parentId;
  while (id && out.length < 8) {
    const up = await api.task(id).catch(() => null);
    if (!up) break;
    out.unshift(up);
    id = up.parentId;
  }
  return out;
}

// PickVal is a rail value that opens a Picker when clicked.
function PickVal(props: {
  editable: boolean;
  more?: boolean;
  choices?: Choice[];
  load?: (q: string) => Promise<Choice[]>;
  onPick: (id: string) => void;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const cls = props.more ? "val rail-more pick" : "val pick";
  if (!props.editable) return <span className={cls}>{props.children}</span>;
  return (
    <span className={cls}>
      <button type="button" className="val-btn" onClick={() => setOpen(!open)} aria-expanded={open}>
        {props.children}
      </button>
      {open && (
        <Picker
          choices={props.choices ?? []}
          load={props.load}
          onClose={() => setOpen(false)}
          onPick={(id) => {
            setOpen(false);
            props.onPick(id);
          }}
        />
      )}
    </span>
  );
}

function Estimate({ task, editable, onSave }: { task: Task; editable: boolean; onSave: (p: Patch) => void }) {
  const { projects, sizes } = useCatalog();
  const scheme = projects.find((p) => p.id === task.projectId)?.estimates ?? "points";
  if (scheme === "none") return null;
  if (scheme === "sizes") {
    return (
      <>
        <span className="label">Size</span>
        <PickVal
          editable={editable}
          choices={[{ id: "", label: "None" }, ...sizes.map((s) => ({ id: s.id, label: s.id, hint: `${s.value}` }))]}
          onPick={(size) => onSave({ size })}
        >
          {task.size || <span className="muted">None</span>}
        </PickVal>
      </>
    );
  }
  return (
    <>
      <span className="label">Estimate</span>
      <span className="val num">
        {editable ? (
          <input
            className="input inline-input"
            type="number"
            min={0}
            step="any"
            aria-label="Estimate in points"
            defaultValue={task.estimate || ""}
            key={`est-${task.version}`}
            placeholder="None"
            onBlur={(e) => Number(e.target.value || 0) !== task.estimate && onSave({ estimate: Number(e.target.value || 0) })}
            onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
          />
        ) : (
          task.estimate || "None"
        )}
        {task.estimate > 0 && <span className="muted">points</span>}
      </span>
    </>
  );
}

// Labels shows a task's labels; typing adds one (Enter or comma),
// Backspace on an empty input removes the last.
function Labels({ task, editable, onSave }: { task: Task; editable: boolean; onSave: (labels: string[]) => void }) {
  const [known, setKnown] = useState<string[]>([]);
  const labels = task.labels ?? [];
  useEffect(() => {
    if (editable)
      api.labels().then(
        (l) => setKnown(l.map((x) => x.label)),
        () => undefined,
      );
  }, [editable]);
  const add = (v: string) => {
    const l = v.trim().toLowerCase();
    if (l && !labels.includes(l)) onSave([...labels, l]);
  };
  return (
    <span className="val">
      {labels.map((l) => (
        <span key={l} className="tag">
          <a href={`${href({ name: "list" })}?label=${encodeURIComponent(l)}`} className="tag-link">
            {l}
          </a>
          {editable && (
            <button type="button" className="tag-x" aria-label={`Remove ${l}`} onClick={() => onSave(labels.filter((x) => x !== l))}>
              ×
            </button>
          )}
        </span>
      ))}
      {editable && (
        <>
          <input
            className="inline-input"
            list="tracker-labels"
            placeholder={labels.length ? "" : "Add a label"}
            aria-label="Add a label"
            onKeyDown={(e) => {
              const input = e.currentTarget;
              if (e.key === "Enter" || e.key === ",") {
                e.preventDefault();
                add(input.value);
                input.value = "";
              } else if (e.key === "Backspace" && !input.value && labels.length) onSave(labels.slice(0, -1));
            }}
            onBlur={(e) => {
              add(e.target.value);
              e.target.value = "";
            }}
          />
          <datalist id="tracker-labels">
            {known.map((l) => (
              <option key={l} value={l} />
            ))}
          </datalist>
        </>
      )}
    </span>
  );
}

function ParentVal({ task, parent, editable, onSave }: { task: Task; parent?: Task; editable: boolean; onSave: (parentId: string) => void }) {
  const { types } = useCatalog();
  const level = types.find((t) => t.id === task.typeId)?.level ?? 0;
  const load = useCallback(
    async (q: string): Promise<Choice[]> => {
      const below = types.filter((t) => t.level <= level).map((t) => t.id);
      const filter = q.trim() ? { op: "and" as const, children: [leaf("text", q), leaf("type", ...below)] } : leaf("type", ...below);
      const found = await api.query({ filter, limit: 20 });
      return [
        { id: "", label: "Top level" },
        ...found
          .filter((t) => t.id !== task.id)
          .map((t) => ({ id: t.id, label: `${t.key} ${t.title}`, icon: <TypeIcon type={types.find((x) => x.id === t.typeId)} /> })),
      ];
    },
    [types, level, task.id],
  );
  return (
    <PickVal editable={editable} more load={load} onPick={onSave}>
      {parent ? (
        <>
          <TypeIcon type={types.find((t) => t.id === parent.typeId)} />
          {parent.key} {parent.title}
        </>
      ) : (
        <span className="muted">{task.parentHidden ? "Hidden parent" : "Top level"}</span>
      )}
    </PickVal>
  );
}

// CustomFields are the project's fields for the task's type, grouped as
// the admin grouped them. Empty ones hide unless the user asks.
function CustomFields(props: { task: Task; fields: ReturnType<typeof fieldsFor>; editable: boolean; onSave: (id: string, values: string[]) => void }) {
  const { task, fields, editable, onSave } = props;
  const [prefs, setPrefs] = usePrefs("detail", { showEmpty: false });
  if (fields.length === 0) return null;
  const filled = (id: string) => (task.fields?.[id]?.length ?? 0) > 0;
  const shown = fields.filter((f) => prefs.showEmpty || filled(f.id));
  const empty = fields.filter((f) => !filled(f.id)).length;
  return (
    <>
      <span className="rail-group rail-more">Fields</span>
      {shown.map((f) => (
        <span key={f.id} style={{ display: "contents" }}>
          <span className="label rail-more">{f.name}</span>
          <span className="val rail-more">
            {editable ? (
              <FieldEditor field={f} values={task.fields?.[f.id] ?? []} onSave={(values) => onSave(f.id, values)} />
            ) : (
              (task.fields?.[f.id] ?? []).join(", ")
            )}
          </span>
        </span>
      ))}
      {empty > 0 && (
        <button type="button" className="link rail-more rail-span" onClick={() => setPrefs({ ...prefs, showEmpty: !prefs.showEmpty })}>
          {prefs.showEmpty ? "Hide empty fields" : `Show ${empty} empty field${empty === 1 ? "" : "s"}`}
        </button>
      )}
    </>
  );
}

function Title({ task, editable, onSave }: { task: Task; editable: boolean; onSave: (title: string) => void }) {
  const [editing, setEditing] = useState(false);
  if (!editing) {
    return (
      <h1
        className="task-title"
        onClick={() => editable && setEditing(true)}
        title={editable ? "Click to edit" : undefined}
        style={editable ? { cursor: "text" } : undefined}
      >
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
      className="input task-title"
      style={{ width: "100%" }}
      autoFocus
      aria-label="Title"
      defaultValue={task.title}
      onBlur={(e) => done(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === "Enter") done(e.currentTarget.value);
        if (e.key === "Escape") setEditing(false);
      }}
    />
  );
}

// Description shows the server-rendered markdown (sanitised there) and
// edits the source.
function Description({ task, editable, onSave }: { task: Task; editable: boolean; onSave: (md: string) => Promise<void> }) {
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(task.description);
  if (editing) {
    const save = async () => {
      await onSave(draft);
      setEditing(false);
    };
    return (
      <div className="editor">
        <MarkdownInput
          value={draft}
          onChange={setDraft}
          onSubmit={save}
          onCancel={() => setEditing(false)}
          rows={10}
          autoFocus
          placeholder="Describe the task. @ mentions someone; keys like BE-12 become links."
        />
        <div className="editor-actions">
          <span className="muted">Markdown · Ctrl+Enter saves</span>
          <button type="button" className="btn btn-ghost" onClick={() => setEditing(false)}>
            Cancel
          </button>
          <button type="button" className="btn btn-primary" onClick={save}>
            Save
          </button>
        </div>
      </div>
    );
  }
  const edit = () => {
    if (!editable) return;
    setDraft(task.description);
    setEditing(true);
  };
  return task.descriptionHtml ? (
    <div
      className="prose"
      onDoubleClick={edit}
      title={editable ? "Double-click to edit" : undefined}
      dangerouslySetInnerHTML={{ __html: task.descriptionHtml }}
    />
  ) : editable ? (
    <button type="button" className="composer composer-btn" onClick={edit}>
      Add a description…
    </button>
  ) : (
    <p className="muted">No description.</p>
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
      className="quick"
      style={{ marginTop: 8 }}
      onSubmit={async (e) => {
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
      <Plus className="ic" />
      <select className="chip" value={type} onChange={(e) => setType(e.target.value)} aria-label="Child's type">
        {allowed.map((t) => (
          <option key={t.id} value={t.id}>
            {t.name}
          </option>
        ))}
      </select>
      <input className="input" name="title" placeholder="Add a child: title, then Enter" aria-label="Child's title" />
      {error && (
        <span role="alert" className="form-error">
          {error}
        </span>
      )}
    </form>
  );
}

type Tab = "all" | "comments" | "history";

// Activity interleaves comments (with their replies) and history, oldest
// first, ending in the composer.
function Activity(props: {
  task: Task;
  comments: Comment[];
  history: Change[];
  name: (id: string) => string;
  me: string;
  editable: boolean;
  label: (id: string) => string;
  fieldName: (id: string) => string | undefined;
  run: (fn: () => Promise<unknown>) => Promise<void>;
}) {
  const { task, comments, history, name, me, editable, label, fieldName, run } = props;
  const [tab, setTab] = useState<Tab>("all");
  const replies = useMemo(() => {
    const m = new Map<string, Comment[]>();
    for (const c of comments) if (c.parentId) m.set(c.parentId, [...(m.get(c.parentId) ?? []), c]);
    return m;
  }, [comments]);
  type Item = { at: string; key: string; node: ReactNode };
  const items: Item[] = [];
  if (tab !== "history") {
    for (const c of comments.filter((c) => !c.parentId)) {
      items.push({
        at: c.created,
        key: c.id,
        node: (
          <div className="tl-item">
            <Avatar id={c.author} name={name(c.author)} large />
            <div className="comment">
              <CommentBody c={c} name={name} mine={c.author === me} run={run} />
              {(replies.get(c.id) ?? []).map((r) => (
                <div key={r.id} className="reply">
                  <CommentBody c={r} name={name} mine={r.author === me} run={run} small />
                </div>
              ))}
              {editable && !c.deleted && <Reply onSend={(body) => run(() => api.addComment(task.id, body, c.id))} />}
            </div>
          </div>
        ),
      });
    }
  }
  if (tab !== "comments") {
    for (const h of history) {
      items.push({
        at: h.time,
        key: `h${h.seq}`,
        node: (
          <div className="tl-ev">
            <Avatar id={h.actor} name={name(h.actor)} />
            <span>
              <b>{name(h.actor) || "System"}</b> {describe(h, label, fieldName, name)} · <time dateTime={h.time}>{when(h.time)}</time>
            </span>
          </div>
        ),
      });
    }
  }
  items.sort((a, b) => a.at.localeCompare(b.at));
  const count = comments.filter((c) => !c.deleted).length;
  return (
    <>
      <div className="block-head">
        <h3>Activity</h3>
        {count > 0 && (
          <span className="n">
            {count} {count === 1 ? "comment" : "comments"}
          </span>
        )}
        <div className="filter-tabs" role="tablist" aria-label="Show">
          {(["all", "comments", "history"] as Tab[]).map((t) => (
            <button key={t} type="button" role="tab" aria-selected={tab === t} className={tab === t ? "on" : ""} onClick={() => setTab(t)}>
              {t === "all" ? "All" : t === "comments" ? "Comments" : "History"}
            </button>
          ))}
        </div>
      </div>
      <div className="tl">
        {items.map((i) => (
          <div key={i.key}>{i.node}</div>
        ))}
      </div>
      {editable && <Composer me={me} name={name(me)} onSend={(body) => run(() => api.addComment(task.id, body))} />}
    </>
  );
}

function CommentBody({
  c,
  name,
  mine,
  run,
  small,
}: {
  c: Comment;
  name: (id: string) => string;
  mine: boolean;
  run: (fn: () => Promise<unknown>) => Promise<void>;
  small?: boolean;
}) {
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(c.body);
  if (c.deleted) {
    return <div className="comment-head muted">{small ? "A reply was deleted." : "This comment was deleted."}</div>;
  }
  return (
    <>
      <div className="comment-head">
        {small && <Avatar id={c.author} name={name(c.author)} />}
        <b>{name(c.author)}</b>
        <span className="muted">
          {when(c.created)}
          {c.edited && " · edited"}
        </span>
        {mine && !editing && (
          <span className="comment-actions">
            <button type="button" className="link" onClick={() => (setDraft(c.body), setEditing(true))}>
              Edit
            </button>
            <button type="button" className="link" onClick={() => window.confirm("Delete this comment?") && run(() => api.deleteComment(c.id))}>
              Delete
            </button>
          </span>
        )}
      </div>
      {editing ? (
        <div className="editor">
          <MarkdownInput
            value={draft}
            onChange={setDraft}
            autoFocus
            rows={3}
            onCancel={() => setEditing(false)}
            onSubmit={() => run(() => api.editComment(c.id, draft)).then(() => setEditing(false))}
          />
          <div className="editor-actions">
            <button type="button" className="btn btn-ghost" onClick={() => setEditing(false)}>
              Cancel
            </button>
            <button type="button" className="btn btn-primary" onClick={() => run(() => api.editComment(c.id, draft)).then(() => setEditing(false))}>
              Save
            </button>
          </div>
        </div>
      ) : (
        <div className="prose" style={{ fontSize: 14 }} dangerouslySetInnerHTML={{ __html: c.html }} />
      )}
    </>
  );
}

function Composer({ me, name, onSend }: { me: string; name: string; onSend: (body: string) => Promise<void> }) {
  const [draft, setDraft] = useState("");
  const [open, setOpen] = useState(false);
  const send = async () => {
    if (!draft.trim()) return;
    await onSend(draft);
    setDraft("");
    setOpen(false);
  };
  return (
    <div className="tl-item" style={{ marginTop: 6 }}>
      <Avatar id={me} name={name} large />
      {open ? (
        <div className="editor" style={{ flex: 1 }}>
          <MarkdownInput
            value={draft}
            onChange={setDraft}
            onSubmit={send}
            onCancel={() => !draft && setOpen(false)}
            rows={4}
            autoFocus
            placeholder="Write a comment…"
          />
          <div className="editor-actions">
            <span className="muted">@ to mention · Ctrl+Enter sends</span>
            <button type="button" className="btn btn-primary" onClick={send} disabled={!draft.trim()}>
              Comment
            </button>
          </div>
        </div>
      ) : (
        <button type="button" className="composer composer-btn" onClick={() => setOpen(true)}>
          Write a comment…{" "}
          <span className="muted" style={{ fontSize: 12 }}>
            @ to mention, keys like BE-12 link
          </span>
        </button>
      )}
    </div>
  );
}

function Reply({ onSend }: { onSend: (body: string) => Promise<void> }) {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState("");
  if (!open) {
    return (
      <button type="button" className="link reply-link" onClick={() => setOpen(true)}>
        Reply
      </button>
    );
  }
  const send = async () => {
    if (!draft.trim()) return;
    await onSend(draft);
    setDraft("");
    setOpen(false);
  };
  return (
    <div className="reply editor">
      <MarkdownInput value={draft} onChange={setDraft} onSubmit={send} onCancel={() => setOpen(false)} rows={2} autoFocus placeholder="Reply…" />
      <div className="editor-actions">
        <button type="button" className="btn btn-ghost" onClick={() => setOpen(false)}>
          Cancel
        </button>
        <button type="button" className="btn btn-primary" onClick={send} disabled={!draft.trim()}>
          Reply
        </button>
      </div>
    </div>
  );
}

// when is a short date: "3 Jan", or the time today.
function when(iso: string): string {
  const d = new Date(iso);
  const now = new Date();
  if (d.toDateString() === now.toDateString()) return d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
  return d.toLocaleDateString(undefined, { day: "numeric", month: "short", ...(d.getFullYear() !== now.getFullYear() ? { year: "numeric" } : {}) });
}

function describe(h: Change, label: (id: string) => string, fieldName: (id: string) => string | undefined, person: (id: string) => string): string {
  if (h.field === "assignee") return h.new ? `assigned this to ${person(h.new) || "someone"}` : `unassigned ${person(h.old) || "it"}`;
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
      return "created this";
    case "archived":
    case "restored":
      return h.field + " this";
    case "description":
      return "changed the description";
    case "attachment":
      return h.new ? `attached ${h.new}` : `removed ${h.old}`;
    case "labels":
      return h.new ? `set the labels to ${h.new}` : "removed the labels";
    case "period":
      return h.new ? `planned this for ${label(h.new)}` : `took this out of ${label(h.old)}`;
    case "start":
    case "due":
      return h.new ? `set the ${h.field === "due" ? "due date" : "start"} to ${h.new}` : `cleared the ${h.field === "due" ? "due date" : "start"}`;
    default:
      if (h.field === "status" || h.field === "type") return `changed ${h.field} from ${label(h.old)} to ${label(h.new)}`;
      return `changed ${h.field}${h.old ? ` from ${h.old}` : ""}${h.new ? ` to ${h.new}` : ""}`;
  }
}
