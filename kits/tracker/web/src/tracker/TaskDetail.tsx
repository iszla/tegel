import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import type { MessageDescriptor } from "@lingui/core";
import { msg, plural } from "@lingui/core/macro";
import { Plural, Trans, useLingui } from "@lingui/react/macro";
import { Archive, ArchiveRestore, Eye, EyeOff, Plus, Search } from "lucide-react";
import { api, categoryLabel, leaf, type Change, type Comment, type Task } from "./api";
import { Avatar, Progress, State, TypeIcon } from "./bits";
import { byId, useCatalog } from "./catalog";
import { FieldEditor } from "./FieldValue";
import { fieldsFor, useFields } from "./fields";
import { link, useCrumb, useEvents, useFormat } from "../workspace";
import { go, href } from "./nav";
import { useNames } from "./people";
import { Picker, loadPeople, type Choice } from "./Picker";
import { usePrefs } from "./prefs";
import { projectColour } from "./colours";
import { StatusLabel, statusIcon } from "./Status";
import { PeriodRail, usePeriods } from "./Planning";
import { LoggedRail } from "./Week";
import { kindName, RemoteLinks, TaskLinks } from "./TaskLinks";
import { Attachments } from "./Attachments";
import { MarkdownInput } from "./MarkdownInput";

type Patch = Parameters<typeof api.update>[1];

// TaskPage is a task on its own page.
export function TaskPage({ params }: { params: Record<string, string> }) {
  const key = params.key.toUpperCase();
  useCrumb(key);
  return <TaskDetail key={key} taskKey={key} />;
}

// TaskDetail is a task on its own page (mode "page", with the properties
// rail on the right) or in the panel over the list or board (mode
// "panel", the rail on top showing the main properties only).
export function TaskDetail({ taskKey, mode = "page" }: { taskKey: string; mode?: "page" | "panel" }) {
  const { t } = useLingui();
  const f = useFormat();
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
      const x = await api.task(taskKey);
      if (x.key !== taskKey && mode === "page") window.history.replaceState(null, "", href({ name: "task", key: x.key })); // an old key
      const [kids, changes, up] = await Promise.all([api.query({ filter: leaf("parent", x.id), archived: x.archived }), api.history(x.id), ancestorsOf(x)]);
      await loadComments(x.id);
      setTask(x);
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

  useEvents(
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
        title={t`${taskKey} doesn't exist`}
        actions={
          <a className="btn btn-primary" href={link("")}>
            <Trans>Go home</Trans>
          </a>
        }
      >
        <Trans>The key may be wrong, or you aren't allowed to see the task.</Trans>
      </State>
    );
  if (!task)
    return error ? (
      <p role="alert">{error}</p>
    ) : (
      <p className="muted">
        <Trans>Loading…</Trans>
      </p>
    );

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
        {task.archived && (
          <span className="tag">
            <Trans>archived</Trans>
          </span>
        )}
        {task.blockers > 0 && (
          <span className="hint-blocked">
            <Trans>blocked by {task.blockers}</Trans>
          </span>
        )}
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
            <h3>
              <Trans>Parts</Trans>
            </h3>
            <span className="n">{children.length > 0 ? t`${doneKids} of ${children.length} done` : t`none`}</span>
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
              {task.progress.hidden > 0 && (
                <div className="row muted">
                  <Trans>{task.progress.hidden} more in projects you can't see</Trans>
                </div>
              )}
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
            label={(id) => statusOf.get(id)?.name ?? typeOf.get(id)?.name ?? periods.find((p) => p.id === id)?.name ?? projectOf.get(id)?.name ?? id}
            fieldName={(id) => allFields.get(id)?.name}
            run={run}
          />
        </div>

        <aside className="td-rail" aria-label={t`Properties`}>
          <div className="rail">
            <span className="label">
              <Trans>Status</Trans>
            </span>
            <PickVal
              editable={editable}
              choices={statuses.map((s) => ({
                id: s.id,
                label: s.name,
                icon: <span className={`st ${statusIcon(s.category)}`} />,
                hint: t(categoryLabel[s.category]),
              }))}
              onPick={(statusId) => patch({ statusId })}
            >
              <StatusLabel category={task.category} name={statusOf.get(task.statusId)?.name ?? ""} />
            </PickVal>
            <span className="label">
              <Trans>Assignee</Trans>
            </span>
            <PickVal editable={editable} load={loadPeople} onPick={(assigneeId) => patch({ assigneeId })}>
              <Avatar id={task.assigneeId} name={name(task.assigneeId)} />
              {task.assigneeId ? (
                name(task.assigneeId)
              ) : (
                <span className="muted">
                  <Trans>Nobody</Trans>
                </span>
              )}
            </PickVal>
            <Estimate task={task} editable={editable} onSave={patch} />
            <span className="label">
              <Trans>Labels</Trans>
            </span>
            <Labels task={task} editable={editable} onSave={(labels) => run(() => api.setLabels(task.id, labels))} />
            <PeriodRail task={task} editable={editable} onSave={patch} />
            <LoggedRail task={task} />

            <span className="label rail-more">
              <Trans>Type</Trans>
            </span>
            <PickVal editable={editable} more choices={types.map((x) => ({ id: x.id, label: x.name, icon: <TypeIcon type={x} /> }))} onPick={(typeId) => patch({ typeId })}>
              <TypeIcon type={typeOf.get(task.typeId)} />
              {typeOf.get(task.typeId)?.name}
            </PickVal>
            <span className="label rail-more">
              <Trans>Belongs to</Trans>
            </span>
            <ParentVal task={task} parent={ancestors[ancestors.length - 1]} editable={editable} onSave={(parentId) => patch({ parentId })} />
            <span className="label rail-more">
              <Trans>Project</Trans>
            </span>
            <PickVal editable={editable} more choices={projects.map((p) => ({ id: p.id, label: `${p.key} · ${p.name}` }))} onPick={(projectId) => patch({ projectId })}>
              <span className="proj" style={{ background: projectColour(task.projectId) }}>
                {project?.key.slice(0, 2) ?? "?"}
              </span>
              {project?.name ?? t`(hidden)`}
            </PickVal>

            <CustomFields task={task} fields={fieldsFor(allFields, task.projectId, task.typeId)} editable={editable} onSave={(id, values) => patch({ fields: { [id]: values } })} />

            <span className="rail-group rail-more">
              <Trans>People and time</Trans>
            </span>
            <span className="label rail-more">
              <Trans>Reporter</Trans>
            </span>
            <span className="val rail-more">
              <Avatar id={task.reporterId} name={name(task.reporterId)} />
              {name(task.reporterId)}
            </span>
            <span className="label rail-more">
              <Trans>Followers</Trans>
            </span>
            <span className="val rail-more">
              <span className="stack">
                {watchers.map((w) => (
                  <Avatar key={w} id={w} name={name(w)} />
                ))}
              </span>
              <button type="button" className="btn btn-ghost" style={{ height: 24, padding: "0 6px" }} onClick={() => run(() => api.watch(task.id, !watching))}>
                {watching ? <EyeOff className="ic" /> : <Eye className="ic" />}
                {watching ? t`Stop following` : t`Follow`}
              </button>
            </span>
            <span className="label rail-more">
              <Trans>Created</Trans>
            </span>
            <span className="val rail-more muted">{f.date(task.created)}</span>
          </div>
          {mode === "panel" ? (
            <a href={href({ name: "task", key: task.key })} className="rail-link">
              <Trans>All properties on the full page</Trans>
            </a>
          ) : (
            <button
              type="button"
              className="btn btn-ghost"
              style={{ marginTop: 12 }}
              onClick={async () => {
                const archived = !task.archived;
                if (archived && children.length > 0 && !window.confirm(t`Archive ${task.key} and everything under it?`)) return;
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
              {task.archived ? t`Restore` : t`Archive`}
            </button>
          )}
        </aside>
      </div>
    </article>
  );
}

// ancestorsOf loads a task's ancestors, top first, as far as the caller
// can see them.
async function ancestorsOf(x: Task): Promise<Task[]> {
  const out: Task[] = [];
  let id = x.parentId;
  while (id && out.length < 8) {
    const up = await api.task(id).catch(() => null);
    if (!up) break;
    out.unshift(up);
    id = up.parentId;
  }
  return out;
}

// PickVal is a rail value that opens a Picker when clicked.
function PickVal(props: { editable: boolean; more?: boolean; choices?: Choice[]; load?: (q: string) => Promise<Choice[]>; onPick: (id: string) => void; children: ReactNode }) {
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
  const { t } = useLingui();
  const { projects, sizes } = useCatalog();
  const scheme = projects.find((p) => p.id === task.projectId)?.estimates ?? "points";
  if (scheme === "none") return null;
  if (scheme === "sizes") {
    return (
      <>
        <span className="label">
          <Trans>Size</Trans>
        </span>
        <PickVal
          editable={editable}
          choices={[{ id: "", label: t`None` }, ...sizes.map((s) => ({ id: s.id, label: s.id, hint: `${s.value}` }))]}
          onPick={(size) => onSave({ size })}
        >
          {task.size || (
            <span className="muted">
              <Trans>None</Trans>
            </span>
          )}
        </PickVal>
      </>
    );
  }
  return (
    <>
      <span className="label">
        <Trans>Estimate</Trans>
      </span>
      <span className="val num">
        {editable ? (
          <input
            className="input inline-input"
            type="number"
            min={0}
            step="any"
            aria-label={t`Estimate in points`}
            defaultValue={task.estimate || ""}
            key={`est-${task.version}`}
            placeholder={t`None`}
            onBlur={(e) => Number(e.target.value || 0) !== task.estimate && onSave({ estimate: Number(e.target.value || 0) })}
            onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
          />
        ) : (
          task.estimate || <Trans>None</Trans>
        )}
        {task.estimate > 0 && (
          <span className="muted">
            <Plural value={task.estimate} one="point" other="points" />
          </span>
        )}
      </span>
    </>
  );
}

// Labels shows a task's labels; typing adds one (Enter or comma),
// Backspace on an empty input removes the last.
function Labels({ task, editable, onSave }: { task: Task; editable: boolean; onSave: (labels: string[]) => void }) {
  const { t } = useLingui();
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
            <button type="button" className="tag-x" aria-label={t`Remove ${l}`} onClick={() => onSave(labels.filter((x) => x !== l))}>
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
            placeholder={labels.length ? "" : t`Add a label`}
            aria-label={t`Add a label`}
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
  const { t } = useLingui();
  const { types } = useCatalog();
  const level = types.find((x) => x.id === task.typeId)?.level ?? 0;
  const load = useCallback(
    async (q: string): Promise<Choice[]> => {
      const below = types.filter((x) => x.level <= level).map((x) => x.id);
      const filter = q.trim() ? { op: "and" as const, children: [leaf("text", q), leaf("type", ...below)] } : leaf("type", ...below);
      const found = await api.query({ filter, limit: 20 });
      return [
        ...(q.trim() ? [] : [{ id: "", label: t`Top level` }]),
        ...found.filter((x) => x.id !== task.id).map((it) => ({ id: it.id, label: `${it.key} ${it.title}`, icon: <TypeIcon type={types.find((x) => x.id === it.typeId)} /> })),
      ];
    },
    [types, level, task.id],
  );
  return (
    <PickVal editable={editable} more load={load} onPick={onSave}>
      {parent ? (
        <>
          <TypeIcon type={types.find((x) => x.id === parent.typeId)} />
          <span className="val-text">
            {parent.key} {parent.title}
          </span>
        </>
      ) : (
        <span className="muted">{task.parentHidden ? t`A task you can't see` : t`Top level`}</span>
      )}
    </PickVal>
  );
}

// CustomFields are the project's fields for the task's type, grouped as
// the admin grouped them. Empty ones hide unless the user asks.
function CustomFields(props: { task: Task; fields: ReturnType<typeof fieldsFor>; editable: boolean; onSave: (id: string, values: string[]) => void }) {
  const { t } = useLingui();
  const { task, fields, editable, onSave } = props;
  const [prefs, setPrefs] = usePrefs("detail", { showEmpty: false });
  if (fields.length === 0) return null;
  const filled = (id: string) => (task.fields?.[id]?.length ?? 0) > 0;
  const shown = fields.filter((f) => prefs.showEmpty || filled(f.id));
  const empty = fields.filter((f) => !filled(f.id)).length;
  return (
    <>
      <span className="rail-group rail-more">
        <Trans>Fields</Trans>
      </span>
      {shown.map((f) => (
        <span key={f.id} style={{ display: "contents" }}>
          <span className="label rail-more">{f.name}</span>
          <span className="val rail-more">
            {editable ? <FieldEditor field={f} values={task.fields?.[f.id] ?? []} onSave={(values) => onSave(f.id, values)} /> : (task.fields?.[f.id] ?? []).join(", ")}
          </span>
        </span>
      ))}
      {empty > 0 && (
        <button type="button" className="link rail-more rail-span" onClick={() => setPrefs({ ...prefs, showEmpty: !prefs.showEmpty })}>
          {prefs.showEmpty ? t`Hide empty fields` : t`${plural(empty, { one: "Show # empty field", other: "Show # empty fields" })}`}
        </button>
      )}
    </>
  );
}

function Title({ task, editable, onSave }: { task: Task; editable: boolean; onSave: (title: string) => void }) {
  const { t } = useLingui();
  const [editing, setEditing] = useState(false);
  if (!editing) {
    return (
      <h1 className="task-title" onClick={() => editable && setEditing(true)} title={editable ? t`Click to edit` : undefined} style={editable ? { cursor: "text" } : undefined}>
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
      aria-label={t`Title`}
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
  const { t } = useLingui();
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
          placeholder={t`Describe the task. @ mentions somebody, and keys such as BE-12 become links.`}
        />
        <div className="editor-actions">
          <span className="muted">
            <Trans>Markdown · Ctrl+Enter saves</Trans>
          </span>
          <button type="button" className="btn btn-ghost" onClick={() => setEditing(false)}>
            <Trans>Cancel</Trans>
          </button>
          <button type="button" className="btn btn-primary" onClick={save}>
            <Trans>Save</Trans>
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
    <div className="prose" onDoubleClick={edit} title={editable ? t`Double-click to edit` : undefined} dangerouslySetInnerHTML={{ __html: task.descriptionHtml }} />
  ) : editable ? (
    <button type="button" className="composer composer-btn" onClick={edit}>
      <Trans>Add a description…</Trans>
    </button>
  ) : (
    <p className="muted">
      <Trans>No description.</Trans>
    </p>
  );
}

// AddChild creates a child; the type defaults to the next level down.
function AddChild({ task, onAdded }: { task: Task; onAdded: () => Promise<void> }) {
  const { t } = useLingui();
  const { types } = useCatalog();
  const level = types.find((x) => x.id === task.typeId)?.level ?? 0;
  const allowed = types.filter((x) => x.level >= level);
  const next = allowed.find((x) => x.level > level) ?? allowed[0];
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
      <select className="chip" value={type} onChange={(e) => setType(e.target.value)} aria-label={t`The part's type`}>
        {allowed.map((x) => (
          <option key={x.id} value={x.id}>
            {x.name}
          </option>
        ))}
      </select>
      <input className="input" name="title" placeholder={t`Add a part: title, then Enter`} aria-label={t`The part's title`} />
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
  const { t } = useLingui();
  const when = useWhen();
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
              <Who name={name(h.actor) || t`System`} automation={h.automation} /> <Did h={h} label={label} fieldName={fieldName} person={name} /> ·{" "}
              <time dateTime={h.time}>{when(h.time)}</time>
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
        <h3>
          <Trans>Activity</Trans>
        </h3>
        {count > 0 && (
          <span className="n">
            <Plural value={count} one="# comment" other="# comments" />
          </span>
        )}
        <div className="filter-tabs" role="tablist" aria-label={t`Show`}>
          {(["all", "comments", "history"] as Tab[]).map((x) => (
            <button key={x} type="button" role="tab" aria-selected={tab === x} className={tab === x ? "on" : ""} onClick={() => setTab(x)}>
              {x === "all" ? t`All` : x === "comments" ? t`Comments` : t`History`}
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

// Who did it. What an automation does, it does in its owner's name, and an
// AI assistant in its person's.
function Who({ name, automation }: { name: string; automation?: string }) {
  if (!automation) return <b>{name}</b>;
  if (automation === "mcp:assistant")
    return (
      <Trans>
        <b>{name}</b> through an AI assistant
      </Trans>
    );
  return (
    <span title={name}>
      <Trans>
        The automation <b>{automation}</b>
      </Trans>
    </span>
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
  const when = useWhen();
  const { t } = useLingui();
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(c.body);
  if (c.deleted) {
    return <div className="comment-head muted">{small ? t`A reply was deleted.` : t`This comment was deleted.`}</div>;
  }
  return (
    <>
      <div className="comment-head">
        {small && <Avatar id={c.author} name={name(c.author)} />}
        <Who name={name(c.author)} automation={c.automation} />
        <span className="muted">
          {when(c.created)}
          {c.edited && (
            <>
              {" · "}
              <Trans>edited</Trans>
            </>
          )}
        </span>
        {mine && !editing && (
          <span className="comment-actions">
            <button type="button" className="link" onClick={() => (setDraft(c.body), setEditing(true))}>
              <Trans>Edit</Trans>
            </button>
            <button type="button" className="link" onClick={() => window.confirm(t`Delete this comment?`) && run(() => api.deleteComment(c.id))}>
              <Trans>Delete</Trans>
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
              <Trans>Cancel</Trans>
            </button>
            <button type="button" className="btn btn-primary" onClick={() => run(() => api.editComment(c.id, draft)).then(() => setEditing(false))}>
              <Trans>Save</Trans>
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
  const { t } = useLingui();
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
          <MarkdownInput value={draft} onChange={setDraft} onSubmit={send} onCancel={() => !draft && setOpen(false)} rows={4} autoFocus placeholder={t`Write a comment…`} />
          <div className="editor-actions">
            <span className="muted">
              <Trans>@ to mention · Ctrl+Enter sends</Trans>
            </span>
            <button type="button" className="btn btn-primary" onClick={send} disabled={!draft.trim()}>
              <Trans>Comment</Trans>
            </button>
          </div>
        </div>
      ) : (
        <button type="button" className="composer composer-btn" onClick={() => setOpen(true)}>
          <Trans>Write a comment…</Trans>
        </button>
      )}
    </div>
  );
}

function Reply({ onSend }: { onSend: (body: string) => Promise<void> }) {
  const { t } = useLingui();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState("");
  if (!open) {
    return (
      <button type="button" className="link reply-link" onClick={() => setOpen(true)}>
        <Trans>Reply</Trans>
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
      <MarkdownInput value={draft} onChange={setDraft} onSubmit={send} onCancel={() => setOpen(false)} rows={2} autoFocus placeholder={t`Reply…`} />
      <div className="editor-actions">
        <button type="button" className="btn btn-ghost" onClick={() => setOpen(false)}>
          <Trans>Cancel</Trans>
        </button>
        <button type="button" className="btn btn-primary" onClick={send} disabled={!draft.trim()}>
          <Trans>Reply</Trans>
        </button>
      </div>
    </div>
  );
}

// useWhen is a short date, "3 Jan", or the time today.
function useWhen() {
  const f = useFormat();
  return (iso: string) => (new Date(iso).toDateString() === new Date().toDateString() ? f.time(iso) : f.shortDate(iso));
}

const fieldNames: Record<string, MessageDescriptor> = {
  title: msg`the title`,
  status: msg`the status`,
  type: msg`the type`,
  estimate: msg`the estimate`,
  size: msg`the size`,
  project: msg`the project`,
  reporter: msg`who reported it`,
  start: msg`the start`,
  due: msg`the due date`,
};

// Did says what somebody did, after their name. Each is a whole sentence,
// for languages with another word order.
function Did({ h, label, fieldName, person }: { h: Change; label: (id: string) => string; fieldName: (id: string) => string | undefined; person: (id: string) => string }) {
  const { t } = useLingui();
  const custom = h.field.startsWith("field:");
  const dated = h.field === "start" || h.field === "due";
  const f = useFormat();
  const value = (v: string) => (dated && v ? f.shortDate(v) : ["status", "type", "period", "project"].includes(h.field) ? label(v) : v);
  const old = value(h.old);
  const now = value(h.new);
  switch (h.field) {
    case "assignee": {
      const who = person(h.new || h.old) || t`somebody`;
      return h.new ? <Trans>gave this to {who}</Trans> : <Trans>took this from {who}</Trans>;
    }
    case "link": {
      const kind = kindName((h.new || h.old).split(":")[0]);
      const link = kind ? t(kind) : "";
      return h.new ? <Trans>added a link ({link})</Trans> : <Trans>removed a link ({link})</Trans>;
    }
    case "created":
      return <Trans>created this</Trans>;
    case "archived":
      return <Trans>archived this</Trans>;
    case "restored":
      return <Trans>restored this</Trans>;
    case "parent":
      return h.new ? <Trans>moved this under another task</Trans> : <Trans>moved this to the top level</Trans>;
    case "description":
      return <Trans>changed the description</Trans>;
    case "attachment":
      return h.new ? <Trans>attached {now}</Trans> : <Trans>removed {old}</Trans>;
    case "labels":
      return h.new ? <Trans>changed the labels to {now}</Trans> : <Trans>removed the labels</Trans>;
    case "period":
      return h.new ? <Trans>planned this for {now}</Trans> : <Trans>took this out of {old}</Trans>;
  }
  const what = custom ? (fieldName(h.field.slice(6)) ?? t`a field that is gone`) : fieldNames[h.field] ? t(fieldNames[h.field]) : h.field;
  if (!h.new) return <Trans>cleared {what}</Trans>;
  if (!h.old || custom)
    return (
      <Trans>
        set {what} to {now}
      </Trans>
    );
  return (
    <Trans>
      changed {what} from {old} to {now}
    </Trans>
  );
}
