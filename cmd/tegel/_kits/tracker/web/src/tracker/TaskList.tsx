import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { msg } from "@lingui/core/macro";
import { Plural, Trans, useLingui } from "@lingui/react/macro";
import { Bookmark, ChevronDown, ChevronRight, Columns3, Plus } from "lucide-react";
import { and, api, categoryLabel, leaf, type Category, type Filter, type SavedView, type Task } from "./api";
import { viewsChanged } from "./views";
import { Avatar, NoProjects, Progress, TypeIcon } from "./bits";
import { byId, useCatalog } from "./catalog";
import { FieldValue } from "./FieldValue";
import { useFields } from "./fields";
import { useCrumb, useEvents } from "../workspace";
import { go, peekHref } from "./nav";
import { useNames } from "./people";
import { Picker, loadPeople, type Choice } from "./Picker";
import { usePrefs } from "./prefs";
import { StatusLabel, statusIcon } from "./Status";
import { useWords } from "./words";

// Columns a user can show, plus custom fields ("field:<id>"); the choice is
// theirs, kept on the server with the list mode.
const columns = {
  status: msg`Status`,
  assignee: msg`Assignee`,
  estimate: msg`Estimate`,
  progress: msg`Progress`,
  type: msg`Type`,
  project: msg`Project`,
  updated: msg`Updated`,
} as const;
type Column = keyof typeof columns;
const defaultColumns: string[] = ["status", "assignee", "estimate", "progress"];
const isColumn = (c: string): c is Column => c in columns;
type Mode = "tree" | "flat";

// The list's filters, kept in the URL so a view can be shared.
type Chips = { project: string; type: string; category: string; label: string; mine: boolean; q: string; top: boolean; archived: boolean };

function readChips(): Chips {
  const s = new URLSearchParams(window.location.search);
  return {
    project: s.get("project") ?? "",
    type: s.get("type") ?? "",
    category: s.get("category") ?? "",
    label: s.get("label") ?? "",
    mine: s.get("mine") === "1",
    q: s.get("q") ?? "",
    top: s.get("top") === "1",
    archived: s.get("archived") === "1",
  };
}

function writeChips(c: Chips) {
  const s = new URLSearchParams();
  if (c.project) s.set("project", c.project);
  if (c.type) s.set("type", c.type);
  if (c.category) s.set("category", c.category);
  if (c.label) s.set("label", c.label);
  if (c.mine) s.set("mine", "1");
  if (c.q) s.set("q", c.q);
  if (c.top) s.set("top", "1");
  if (c.archived) s.set("archived", "1");
  const qs = s.toString();
  window.history.replaceState(null, "", window.location.pathname + (qs ? `?${qs}` : ""));
}

function toFilter(c: Chips, me: string): Filter {
  const parts: Filter[] = [];
  if (c.project) parts.push(leaf("project", c.project));
  if (c.type) parts.push(leaf("type", c.type));
  if (c.category) parts.push(leaf("category", c.category));
  if (c.label) parts.push(leaf("label", c.label));
  if (c.mine) parts.push(leaf("assignee", me));
  if (c.q.trim()) parts.push(leaf("text", c.q.trim()));
  if (c.top) parts.push(leaf("parent", ""));
  if (c.archived) parts.push(leaf("archived", "yes"));
  return and(...parts);
}

// A row of the list. In tree mode, ancestors that don't match the filter
// are shown greyed out (context) so matches keep their place.
export type Row = { task: Task; depth: number; context: boolean; kids: number };

export function buildRows(tasks: Task[], context: Task[], mode: Mode, collapsed: Set<string>): Row[] {
  if (mode === "flat") return tasks.map((task) => ({ task, depth: 0, context: false, kids: 0 }));
  const all = new Map<string, { task: Task; context: boolean }>();
  for (const x of context) all.set(x.id, { task: x, context: true });
  for (const x of tasks) all.set(x.id, { task: x, context: false });
  const children = new Map<string, Task[]>();
  const roots: Task[] = [];
  for (const { task } of all.values()) {
    if (task.parentId && all.has(task.parentId)) children.set(task.parentId, [...(children.get(task.parentId) ?? []), task]);
    else roots.push(task);
  }
  const rows: Row[] = [];
  const walk = (x: Task, depth: number) => {
    const kids = children.get(x.id) ?? [];
    rows.push({ task: x, depth, context: all.get(x.id)!.context, kids: kids.length });
    if (!collapsed.has(x.id)) for (const k of kids) walk(k, depth + 1);
  };
  for (const r of roots) walk(r, 0);
  return rows;
}

type Undo = { label: string; run: () => Promise<void> };
type Patch = Parameters<typeof api.update>[1];

export function TaskList() {
  const { t } = useLingui();
  const words = useWords();
  const { me, types, statuses, projects } = useCatalog();
  const [chips, setChips] = useState(readChips);
  const [prefs, setPrefs] = usePrefs<{ columns: string[]; mode: Mode }>("list", { columns: defaultColumns, mode: "tree" });
  const fields = useFields(useMemo(() => projects.map((p) => p.id), [projects]));
  const projectKey = (id: string) => projects.find((p) => p.id === id)?.key ?? "";
  const label = (c: string) => {
    if (isColumn(c)) return t(columns[c]);
    const f = fields.get(c.slice(6));
    return f ? `${f.name} (${projectKey(f.projectId)})` : "";
  };
  // Columns of fields that are gone, or hidden, drop out.
  const shown = prefs.columns.filter((c) => isColumn(c) || fields.has(c.slice(6)));
  const choices = [...(Object.keys(columns) as string[]), ...[...fields.keys()].map((id) => `field:${id}`)];
  const [tasks, setTasks] = useState<Task[] | null>(null);
  const [context, setContext] = useState<Task[]>([]);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<Set<string>>(new Set());
  // The focus follows its task when the list is sorted anew.
  const [focused, setFocused] = useState("");
  const [menu, setMenu] = useState<"" | "status" | "assignee" | "columns">("");
  const [undo, setUndo] = useState<Undo | null>(null);
  const typeOf = useMemo(() => byId(types), [types]);
  const statusOf = useMemo(() => byId(statuses), [statuses]);
  const projectOf = useMemo(() => byId(projects), [projects]);
  const name = useNames(useMemo(() => [...new Set((tasks ?? []).map((x) => x.assigneeId).filter(Boolean))], [tasks]));
  const project = projectOf.get(chips.project);
  useCrumb(project?.name ?? "");

  useEffect(() => {
    writeChips(chips);
    let live = true;
    const timer = window.setTimeout(
      async () => {
        try {
          const found = await api.query({ filter: toFilter(chips, me.id), archived: chips.archived, limit: 500 });
          // Tree mode also loads the ancestors of matches that didn't match.
          const ids = new Set(found.map((x) => x.id));
          let missing = [...new Set(found.map((x) => x.parentId).filter((p) => p && !ids.has(p)))];
          const ctx: Task[] = [];
          for (let depth = 0; prefs.mode === "tree" && missing.length && depth < 6; depth++) {
            const more = await api.query({ filter: leaf("id", ...missing), archived: chips.archived, limit: 500 });
            for (const x of more) (ctx.push(x), ids.add(x.id));
            missing = [...new Set(more.map((x) => x.parentId).filter((p) => p && !ids.has(p)))];
          }
          if (live) (setTasks(found), setContext(ctx), setError(""));
        } catch (e) {
          if (live) setError((e as Error).message);
        }
      },
      chips.q ? 150 : 0,
    );
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [chips, me.id, reload, prefs.mode]);

  // Anyone's change to a task the user can see reloads the list (debounced).
  const timer = useRef<number | undefined>(undefined);
  const later = useCallback(() => {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setReload((n) => n + 1), 300);
  }, []);
  useEvents(["tasks"], later, later);

  const rows = useMemo(() => buildRows(tasks ?? [], context, prefs.mode, collapsed), [tasks, context, prefs.mode, collapsed]);
  const focus = rows.findIndex((r) => r.task.id === focused);
  const setFocus = (i: number) => setFocused(rows[i]?.task.id ?? "");
  const set = (patch: Partial<Chips>) => setChips((c) => ({ ...c, ...patch }));
  const toggleColumn = (c: string) => {
    const next = shown.includes(c) ? shown.filter((x) => x !== c) : choices.filter((x) => x === c || shown.includes(x));
    setPrefs({ ...prefs, columns: next });
  };
  const flip = (s: Set<string>, id: string) => {
    const n = new Set(s);
    if (n.has(id)) n.delete(id);
    else n.add(id);
    return n;
  };

  // Edits apply to the selection, or else to the focused row, with one undo.
  const targets = () => {
    const ids = selected.size ? [...selected] : rows[focus] ? [rows[focus].task.id] : [];
    return [...(tasks ?? []), ...context].filter((x) => ids.includes(x.id));
  };
  async function apply(what: string, change: (t: Task) => Patch, revert: (t: Task) => Patch) {
    const list = targets();
    setMenu("");
    if (!list.length) return;
    try {
      await Promise.all(list.map((x) => api.update(x.id, change(x))));
      setUndo({ label: `${what}: ${words.tasks(list.length)}`, run: async () => void (await Promise.all(list.map((x) => api.update(x.id, revert(x))))) });
      setReload((n) => n + 1);
    } catch (e) {
      setError((e as Error).message);
    }
  }
  async function archive() {
    const list = targets();
    const to = !chips.archived;
    if (!list.length) return;
    try {
      await Promise.all(list.map((x) => api.archive(x.id, to)));
      setUndo({ label: `${to ? t`Archived` : t`Restored`}: ${words.tasks(list.length)}`, run: async () => void (await Promise.all(list.map((x) => api.archive(x.id, !to)))) });
      setSelected(new Set());
      setReload((n) => n + 1);
    } catch (e) {
      setError((e as Error).message);
    }
  }
  useEffect(() => {
    if (!undo) return;
    const x = window.setTimeout(() => setUndo(null), 8000);
    return () => window.clearTimeout(x);
  }, [undo]);

  const canEdit = !chips.archived; // archived tasks can only be restored

  // Keyboard: j/k move, Enter opens, x selects, s status, a assignee, Escape clears.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement;
      if (e.metaKey || e.ctrlKey || e.altKey || el.closest("input, textarea, select, [contenteditable=true], .menu")) return;
      const row = rows[focus];
      if (e.key === "j" || e.key === "ArrowDown") setFocus(Math.min(focus + 1, rows.length - 1));
      else if (e.key === "k" || e.key === "ArrowUp") setFocus(Math.max(focus - 1, 0));
      else if (e.key === "Enter" && row) go(peekHref(row.task.key));
      else if (e.key === "x" && row) setSelected((s) => flip(s, row.task.id));
      else if (e.key === "s" && canEdit && (row || selected.size)) setMenu("status");
      else if (e.key === "a" && canEdit && (row || selected.size)) setMenu("assignee");
      else if (e.key === "Escape") (setSelected(new Set()), setMenu(""), setFocus(-1));
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [rows, focus, selected, canEdit]);

  const statusChoices: Choice[] = statuses.map((s) => ({ id: s.id, label: s.name, icon: <span className={`st ${statusIcon(s.category)}`} /> }));
  const editing = selected.size > 0 || menu === "status" || menu === "assignee";

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>{project ? project.name : t`Tasks`}</h1>
          <p className="sub">{tasks === null ? t`Loading…` : tasks.length >= 500 ? t`The first 500 tasks` : words.tasks(tasks.length)}</p>
        </div>
        <div className="actions">
          <SaveView project={chips.project} />
          <div className="seg" role="group" aria-label={t`List mode`}>
            {(["tree", "flat"] as Mode[]).map((m) => (
              <button key={m} type="button" className={prefs.mode === m ? "on" : ""} aria-pressed={prefs.mode === m} onClick={() => setPrefs({ ...prefs, mode: m })}>
                {m === "tree" ? t`Tree` : t`Flat`}
              </button>
            ))}
          </div>
          <span className="pick">
            <button type="button" className="btn" onClick={() => setMenu(menu === "columns" ? "" : "columns")} aria-expanded={menu === "columns"}>
              <Columns3 className="ic" />
              <Trans>Columns</Trans>
            </button>
            {menu === "columns" && (
              <div className="menu" style={{ left: "auto", right: 0 }} role="dialog" aria-label={t`Columns`}>
                <ul>
                  {choices.map((c) => (
                    <li key={c} onMouseDown={(e) => (e.preventDefault(), toggleColumn(c))}>
                      <span className={shown.includes(c) ? "cb on" : "cb"} aria-hidden="true" />
                      <span className="menu-label">{label(c)}</span>
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </span>
        </div>
      </div>
      {projects.length > 0 && (
        <div className="toolbar">
          <input type="search" className="chip-search" placeholder={t`Filter by text`} value={chips.q} onChange={(e) => set({ q: e.target.value })} aria-label={t`Text`} />
          <select className="chip" value={chips.project} onChange={(e) => set({ project: e.target.value })} aria-label={t`Project`}>
            <option value="">
              <Trans>All projects</Trans>
            </option>
            {projects.map((p) => (
              <option key={p.id} value={p.id}>
                {p.key} · {p.name}
              </option>
            ))}
          </select>
          <select className="chip" value={chips.type} onChange={(e) => set({ type: e.target.value })} aria-label={t`Type`}>
            <option value="">
              <Trans>Any type</Trans>
            </option>
            {types.map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
          </select>
          <select className="chip" value={chips.category} onChange={(e) => set({ category: e.target.value })} aria-label={t`State`}>
            <option value="">
              <Trans>Any state</Trans>
            </option>
            {(Object.keys(categoryLabel) as Category[]).map((c) => (
              <option key={c} value={c}>
                {t(categoryLabel[c])}
              </option>
            ))}
          </select>
          <LabelChip value={chips.label} onChange={(label) => set({ label })} />
          <button type="button" className={chips.mine ? "chip on" : "chip"} aria-pressed={chips.mine} onClick={() => set({ mine: !chips.mine })}>
            <Trans>Assigned to me</Trans>
          </button>
          <button type="button" className={chips.top ? "chip on" : "chip"} aria-pressed={chips.top} onClick={() => set({ top: !chips.top })}>
            <Trans>Top level only</Trans>
          </button>
          <button type="button" className={chips.archived ? "chip on" : "chip"} aria-pressed={chips.archived} onClick={() => (setSelected(new Set()), set({ archived: !chips.archived }))}>
            <Trans>Archived</Trans>
          </button>
        </div>
      )}
      <QuickCreate defaultProject={chips.project} onCreated={() => setReload((n) => n + 1)} />
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      {projects.length === 0 ? null : tasks !== null && rows.length === 0 ? (
        <div className="tbl-wrap empty">
          <Trans>No tasks match these filters.</Trans>
        </div>
      ) : (
        <div className="tbl-wrap">
          <table className="tbl">
            <thead>
              <tr>
                <th className="cbcell" aria-label={t`Select`} />
                <th>
                  <Trans>Task</Trans>
                </th>
                {shown.map((c) => (
                  <th key={c}>{label(c)}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map(({ task: x, depth, context: ctx, kids }, i) => (
                <tr key={x.id} className={[selected.has(x.id) ? "sel" : "", ctx ? "ctx" : "", i === focus ? "focus" : ""].join(" ")} onMouseDown={() => setFocus(i)}>
                  <td className="cbcell">
                    <button
                      type="button"
                      className={selected.has(x.id) ? "cb on" : "cb"}
                      aria-label={t`Select ${x.key}`}
                      aria-pressed={selected.has(x.id)}
                      onClick={() => setSelected((s) => flip(s, x.id))}
                    />
                  </td>
                  <td style={{ maxWidth: 560 }}>
                    <div className="tcell" style={{ paddingLeft: depth * 22 }}>
                      {prefs.mode === "tree" &&
                        (kids ? (
                          <button
                            type="button"
                            className="twist"
                            aria-label={collapsed.has(x.id) ? t`Expand` : t`Collapse`}
                            aria-expanded={!collapsed.has(x.id)}
                            onClick={() => setCollapsed((c) => flip(c, x.id))}
                          >
                            {collapsed.has(x.id) ? <ChevronRight className="ic" /> : <ChevronDown className="ic" />}
                          </button>
                        ) : (
                          <span className="twist" />
                        ))}
                      <TypeIcon type={typeOf.get(x.typeId)} />
                      <span className="key">{x.key}</span>
                      <a href={peekHref(x.key)} className="title">
                        {x.title}
                      </a>
                      {x.blockers > 0 && (
                        <span className="hint-blocked">
                          <Trans>blocked by {x.blockers}</Trans>
                        </span>
                      )}
                      {collapsed.has(x.id) && kids > 0 && <span className="hidden-more">+{kids}</span>}
                    </div>
                  </td>
                  {shown.map((c) => (
                    <td key={c}>
                      {c === "type" && (typeOf.get(x.typeId)?.name ?? x.typeId)}
                      {c === "status" && <StatusLabel category={x.category} name={statusOf.get(x.statusId)?.name ?? x.statusId} />}
                      {c === "assignee" && (
                        <span className="tcell">
                          <Avatar id={x.assigneeId} name={name(x.assigneeId)} />
                          {x.assigneeId && name(x.assigneeId)}
                        </span>
                      )}
                      {c === "estimate" && <span className="num">{x.size || (x.estimate ? words.num(x.estimate) : "")}</span>}
                      {c === "progress" && <Progress task={x} />}
                      {c === "project" && (projectOf.get(x.projectId)?.key ?? "")}
                      {c === "updated" && words.day(x.updated)}
                      {c.startsWith("field:") && fields.get(c.slice(6)) && <FieldValue field={fields.get(c.slice(6))!} values={x.fields?.[c.slice(6)]} />}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {editing && (
        <div className="bulkbar fixed" role="toolbar" aria-label={t`Edit tasks`}>
          <span className="bulk-count">{selected.size ? <Plural value={selected.size} one="# selected" other="# selected" /> : rows[focus]?.task.key}</span>
          <span className="sep" />
          {canEdit && (
            <>
              <span className="pick">
                <button type="button" className="btn" onClick={() => setMenu(menu === "status" ? "" : "status")}>
                  <Trans>Status</Trans> <span className="kbd">S</span>
                </button>
                {menu === "status" && (
                  <Picker
                    up
                    choices={statusChoices}
                    placeholder={t`Set status`}
                    onClose={() => setMenu("")}
                    onPick={(id) =>
                      void apply(
                        statusOf.get(id)?.name ?? id,
                        () => ({ statusId: id }),
                        (x) => ({ statusId: x.statusId }),
                      )
                    }
                  />
                )}
              </span>
              <span className="pick">
                <button type="button" className="btn" onClick={() => setMenu(menu === "assignee" ? "" : "assignee")}>
                  <Trans>Assignee</Trans> <span className="kbd">A</span>
                </button>
                {menu === "assignee" && (
                  <Picker
                    up
                    choices={[]}
                    load={loadPeople}
                    placeholder={t`Assign to`}
                    onClose={() => setMenu("")}
                    onPick={(id) =>
                      void apply(
                        id ? t`Assigned` : t`Unassigned`,
                        () => ({ assigneeId: id }),
                        (x) => ({ assigneeId: x.assigneeId }),
                      )
                    }
                  />
                )}
              </span>
            </>
          )}
          {selected.size > 0 && (
            <>
              <button type="button" className="btn" onClick={() => void archive()}>
                {chips.archived ? <Trans>Restore</Trans> : <Trans>Archive</Trans>}
              </button>
              <span className="sep" />
              <button type="button" className="btn" onClick={() => setSelected(new Set())}>
                <Trans>Clear</Trans> <span className="kbd">Esc</span>
              </button>
            </>
          )}
        </div>
      )}
      {undo && (
        <div className="toast fixed" role="status">
          {undo.label}
          <button type="button" className="btn btn-ghost" onClick={() => void undo.run().then(() => (setUndo(null), setReload((n) => n + 1)))}>
            <Trans>Undo</Trans>
          </button>
        </div>
      )}
    </section>
  );
}

// QuickCreate adds a task from one line: project, type and title.
function QuickCreate({ defaultProject, onCreated }: { defaultProject: string; onCreated: () => void }) {
  const { t } = useLingui();
  const { projects, types } = useCatalog();
  const [project, setProject] = useState(defaultProject || projects[0]?.id || "");
  const [type, setType] = useState(types.find((x) => x.id === "task")?.id ?? types[0]?.id ?? "");
  const [error, setError] = useState("");
  useEffect(() => {
    if (defaultProject) setProject(defaultProject);
  }, [defaultProject]);
  if (projects.length === 0) return <NoProjects />;

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = e.currentTarget;
    const title = String(new FormData(form).get("title")).trim();
    if (!title) return;
    try {
      await api.create({ projectId: project, typeId: type, title });
      form.reset();
      setError("");
      onCreated();
    } catch (err) {
      setError((err as Error).message);
    }
  }

  return (
    <form className="quick" onSubmit={submit}>
      <Plus className="ic" style={{ color: "var(--icon)" }} aria-hidden="true" />
      <select className="chip" value={project} onChange={(e) => setProject(e.target.value)} aria-label={t`New task's project`}>
        {projects.map((p) => (
          <option key={p.id} value={p.id}>
            {p.key}
          </option>
        ))}
      </select>
      <select className="chip" value={type} onChange={(e) => setType(e.target.value)} aria-label={t`New task's type`}>
        {types.map((x) => (
          <option key={x.id} value={x.id}>
            {x.name}
          </option>
        ))}
      </select>
      <input name="title" className="input" placeholder={t`New task: type a title and press Enter`} aria-label={t`New task's title`} />
      {error && (
        <span role="alert" className="form-error">
          {error}
        </span>
      )}
    </form>
  );
}

// LabelChip filters by one label, from those in use.
function LabelChip({ value, onChange }: { value: string; onChange: (label: string) => void }) {
  const { t } = useLingui();
  const [labels, setLabels] = useState<string[]>([]);
  useEffect(() => {
    api.labels().then(
      (l) => setLabels(l.map((x) => x.label)),
      () => undefined,
    );
  }, []);
  if (labels.length === 0 && !value) return null;
  return (
    <select className={value ? "chip on" : "chip"} value={value} onChange={(e) => onChange(e.target.value)} aria-label={t`Label`}>
      <option value="">
        <Trans>Any label</Trans>
      </option>
      {[...new Set([value, ...labels].filter(Boolean))].map((l) => (
        <option key={l} value={l}>
          {l}
        </option>
      ))}
    </select>
  );
}

// SaveView saves the list's current filters under a name: for the user,
// for the filtered project (its leads), or for everyone (admins).
function SaveView({ project }: { project: string }) {
  const { t } = useLingui();
  const { me, projects } = useCatalog();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [scope, setScope] = useState<"personal" | "project" | "tenant">("personal");
  const [error, setError] = useState("");
  const box = useRef<HTMLFormElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && setOpen(false);
    document.addEventListener("mousedown", away);
    return () => document.removeEventListener("mousedown", away);
  }, [open]);
  const p = projects.find((x) => x.id === project);
  return (
    <span className="pick">
      <button type="button" className="btn" onClick={() => setOpen(!open)} aria-expanded={open}>
        <Bookmark className="ic" />
        <Trans>Save view</Trans>
      </button>
      {open && (
        <form
          ref={box}
          className="menu menu-form"
          style={{ left: "auto", right: 0 }}
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              await api.saveView({
                name,
                scope,
                projectId: scope === "project" ? project : undefined,
                query: window.location.search.replace(/^\?/, ""),
              } as SavedView);
              viewsChanged();
              setOpen(false);
              setName("");
              setError("");
            } catch (err) {
              setError((err as Error).message);
            }
          }}
        >
          <input
            className="menu-input"
            autoFocus
            required
            maxLength={80}
            placeholder={t`Name of the view`}
            aria-label={t`Name of the view`}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <label className="check">
            <input type="radio" name="scope" checked={scope === "personal"} onChange={() => setScope("personal")} /> <Trans>Only me</Trans>
          </label>
          {p && (
            <label className="check">
              <input type="radio" name="scope" checked={scope === "project"} onChange={() => setScope("project")} /> <Trans>Everyone in {p.name}</Trans>
            </label>
          )}
          {me.admin && (
            <label className="check">
              <input type="radio" name="scope" checked={scope === "tenant"} onChange={() => setScope("tenant")} /> <Trans>Everyone</Trans>
            </label>
          )}
          {error && (
            <p role="alert" className="form-error">
              {error}
            </p>
          )}
          <button type="submit" className="btn btn-primary">
            <Trans>Save</Trans>
          </button>
        </form>
      )}
    </span>
  );
}
