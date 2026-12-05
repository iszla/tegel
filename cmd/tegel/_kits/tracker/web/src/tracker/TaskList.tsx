import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { and, api, categoryLabel, leaf, type Category, type Filter, type Task } from "./api";
import { byId, useCatalog } from "./catalog";
import { FieldValue } from "./FieldValue";
import { useFields } from "./fields";
import { useLive } from "./live";
import { usePrefs } from "./prefs";
import { href } from "./nav";
import { useNames } from "./people";
import { StatusLabel } from "./Status";
import { Progress } from "./Progress";

// Columns a user can show, plus custom fields ("field:<id>"); the choice is
// theirs, kept on the server.
const columns = {
  type: "Type",
  status: "Status",
  assignee: "Assignee",
  estimate: "Estimate",
  progress: "Progress",
  project: "Project",
  updated: "Updated",
} as const;
type Column = keyof typeof columns;
const defaultColumns: string[] = ["type", "status", "assignee", "progress"];
const isColumn = (c: string): c is Column => c in columns;

// The list's filters, kept in the URL so a view can be shared.
type Chips = { project: string; type: string; category: string; mine: boolean; q: string; top: boolean };

function readChips(): Chips {
  const s = new URLSearchParams(window.location.search);
  return {
    project: s.get("project") ?? "",
    type: s.get("type") ?? "",
    category: s.get("category") ?? "",
    mine: s.get("mine") === "1",
    q: s.get("q") ?? "",
    top: s.get("top") === "1",
  };
}

function writeChips(c: Chips) {
  const s = new URLSearchParams();
  if (c.project) s.set("project", c.project);
  if (c.type) s.set("type", c.type);
  if (c.category) s.set("category", c.category);
  if (c.mine) s.set("mine", "1");
  if (c.q) s.set("q", c.q);
  if (c.top) s.set("top", "1");
  const qs = s.toString();
  window.history.replaceState(null, "", window.location.pathname + (qs ? `?${qs}` : ""));
}

function toFilter(c: Chips, me: string): Filter {
  const parts: Filter[] = [];
  if (c.project) parts.push(leaf("project", c.project));
  if (c.type) parts.push(leaf("type", c.type));
  if (c.category) parts.push(leaf("category", c.category));
  if (c.mine) parts.push(leaf("assignee", me));
  if (c.q.trim()) parts.push(leaf("text", c.q.trim()));
  if (c.top) parts.push(leaf("parent", ""));
  return and(...parts);
}

export function TaskList() {
  const { me, types, statuses, projects } = useCatalog();
  const [chips, setChips] = useState(readChips);
  const [prefs, setPrefs] = usePrefs("list", { columns: defaultColumns });
  const fields = useFields(useMemo(() => projects.map((p) => p.id), [projects]));
  const projectKey = (id: string) => projects.find((p) => p.id === id)?.key ?? "";
  const label = (c: string) => {
    if (isColumn(c)) return columns[c];
    const f = fields.get(c.slice(6));
    return f ? `${f.name} (${projectKey(f.projectId)})` : "";
  };
  // Columns of fields that are gone, or hidden, drop out.
  const shown = prefs.columns.filter((c) => isColumn(c) || fields.has(c.slice(6)));
  const choices = [...(Object.keys(columns) as string[]), ...[...fields.keys()].map((id) => `field:${id}`)];
  const [tasks, setTasks] = useState<Task[] | null>(null);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const typeOf = useMemo(() => byId(types), [types]);
  const statusOf = useMemo(() => byId(statuses), [statuses]);
  const projectOf = useMemo(() => byId(projects), [projects]);
  const name = useNames(useMemo(() => [...new Set((tasks ?? []).map((t) => t.assigneeId).filter(Boolean))], [tasks]));

  useEffect(() => {
    writeChips(chips);
    let live = true;
    const timer = window.setTimeout(async () => {
      try {
        const found = await api.query({ filter: toFilter(chips, me.id), limit: 500 });
        if (live) {
          setTasks(found);
          setError("");
        }
      } catch (e) {
        if (live) setError((e as Error).message);
      }
    }, chips.q ? 150 : 0);
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [chips, me.id, reload]);

  // Anyone's change to a task the user can see reloads the list (debounced).
  const timer = useRef<number | undefined>(undefined);
  const later = () => {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setReload((n) => n + 1), 300);
  };
  useLive(["tasks"], later, later);

  const set = (patch: Partial<Chips>) => setChips((c) => ({ ...c, ...patch }));
  const toggle = (c: string) => {
    const next = shown.includes(c) ? shown.filter((x) => x !== c) : choices.filter((x) => x === c || shown.includes(x));
    setPrefs({ ...prefs, columns: next });
  };

  return (
    <section>
      <div className="tracker-chips">
        <input type="search" placeholder="Filter by text" value={chips.q} onChange={(e) => set({ q: e.target.value })} aria-label="Text" />
        <select value={chips.project} onChange={(e) => set({ project: e.target.value })} aria-label="Project">
          <option value="">All projects</option>
          {projects.map((p) => (
            <option key={p.id} value={p.id}>
              {p.key} · {p.name}
            </option>
          ))}
        </select>
        <select value={chips.type} onChange={(e) => set({ type: e.target.value })} aria-label="Type">
          <option value="">All types</option>
          {types.map((t) => (
            <option key={t.id} value={t.id}>
              {t.name}
            </option>
          ))}
        </select>
        <select value={chips.category} onChange={(e) => set({ category: e.target.value })} aria-label="Category">
          <option value="">Any state</option>
          {(Object.keys(categoryLabel) as Category[]).map((c) => (
            <option key={c} value={c}>
              {categoryLabel[c]}
            </option>
          ))}
        </select>
        <label>
          <input type="checkbox" checked={chips.mine} onChange={(e) => set({ mine: e.target.checked })} /> Mine
        </label>
        <label>
          <input type="checkbox" checked={chips.top} onChange={(e) => set({ top: e.target.checked })} /> Top level only
        </label>
        <details className="tracker-columns">
          <summary>Columns</summary>
          {choices.map((c) => (
            <label key={c}>
              <input type="checkbox" checked={shown.includes(c)} onChange={() => toggle(c)} /> {label(c)}
            </label>
          ))}
        </details>
      </div>
      <QuickCreate defaultProject={chips.project} onCreated={() => setReload((n) => n + 1)} />
      {error && <p role="alert">{error}</p>}
      {tasks === null ? (
        <p className="muted">Loading…</p>
      ) : tasks.length === 0 ? (
        <p className="muted">No tasks match.</p>
      ) : (
        <table className="tracker-table">
          <thead>
            <tr>
              <th>Key</th>
              <th>Title</th>
              {shown.map((c) => (
                <th key={c}>{label(c)}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {tasks.map((t) => (
              <tr key={t.id}>
                <td className="key">
                  <a href={href({ name: "task", key: t.key })}>{t.key}</a>
                </td>
                <td>
                  <a href={href({ name: "task", key: t.key })} className="plain">
                    {t.title}
                  </a>
                </td>
                {shown.map((c) => (
                  <td key={c}>
                    {c === "type" && <TypeBadge id={t.typeId} name={typeOf.get(t.typeId)?.name} color={typeOf.get(t.typeId)?.color} />}
                    {c === "status" && <StatusLabel category={t.category} name={statusOf.get(t.statusId)?.name ?? t.statusId} />}
                    {c === "assignee" && name(t.assigneeId)}
                    {c === "estimate" && (t.size || t.estimate || "")}
                    {c === "progress" && <Progress task={t} />}
                    {c === "project" && (projectOf.get(t.projectId)?.key ?? "")}
                    {c === "updated" && new Date(t.updated).toLocaleDateString()}
                    {c.startsWith("field:") && fields.get(c.slice(6)) && <FieldValue field={fields.get(c.slice(6))!} values={t.fields?.[c.slice(6)]} />}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}

export function TypeBadge({ id, name, color }: { id: string; name?: string; color?: string }) {
  return (
    <span className="tracker-type" style={{ borderColor: color }}>
      {name ?? id}
    </span>
  );
}

// QuickCreate adds a task from one line: project, type and title.
function QuickCreate({ defaultProject, onCreated }: { defaultProject: string; onCreated: () => void }) {
  const { projects, types } = useCatalog();
  const [project, setProject] = useState(defaultProject || projects[0]?.id || "");
  const [type, setType] = useState(types.find((t) => t.id === "task")?.id ?? types[0]?.id ?? "");
  const [error, setError] = useState("");
  useEffect(() => {
    if (defaultProject) setProject(defaultProject);
  }, [defaultProject]);
  if (projects.length === 0) return <p className="muted">No projects yet. Create one under Admin.</p>;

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
    <form className="tracker-quick" onSubmit={submit}>
      <select value={project} onChange={(e) => setProject(e.target.value)} aria-label="New task's project">
        {projects.map((p) => (
          <option key={p.id} value={p.id}>
            {p.key}
          </option>
        ))}
      </select>
      <select value={type} onChange={(e) => setType(e.target.value)} aria-label="New task's type">
        {types.map((t) => (
          <option key={t.id} value={t.id}>
            {t.name}
          </option>
        ))}
      </select>
      <input name="title" placeholder="New task: type a title and press Enter" aria-label="New task's title" />
      {error && <span role="alert">{error}</span>}
    </form>
  );
}
