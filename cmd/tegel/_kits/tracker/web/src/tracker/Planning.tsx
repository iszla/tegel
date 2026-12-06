import { useCallback, useEffect, useMemo, useState } from "react";
import { ChevronLeft, ChevronRight, Plus, X } from "lucide-react";
import { and, api, leaf, type Period, type Plan, type Task } from "./api";
import { Avatar, TypeIcon } from "./bits";
import { byId, useCatalog } from "./catalog";
import { useLive } from "./live";
import { go, href, peekHref } from "./nav";
import { useNames } from "./people";
import { projectColour } from "./Shell";
import { statusIcon } from "./Status";

const day = 86_400_000;
const utc = (d: string) => Date.parse(`${d}T00:00:00Z`);
const iso = (ms: number) => new Date(ms).toISOString().slice(0, 10);
const fmt = (d: string, year = false) =>
  new Date(utc(d)).toLocaleDateString(undefined, { day: "numeric", month: "short", year: year ? "numeric" : undefined, timeZone: "UTC" });
const pts = (n: number) => (Math.round(n * 10) / 10).toString();

// Planning is one period: capacity against committed points per project,
// the targeted tasks with inline start and due dates, and the backlog of
// tasks with no period. Periods are back to back; admins add the next one.
export function Planning({ id }: { id?: string }) {
  const { me } = useCatalog();
  const [periods, setPeriods] = useState<Period[] | null>(null);
  const [plan, setPlan] = useState<Plan | null>(null);
  const [error, setError] = useState("");

  const loadPeriods = useCallback(() => api.periods().then(setPeriods, (e: Error) => setError(e.message)), []);
  useEffect(() => void loadPeriods(), [loadPeriods]);

  const today = iso(Date.now());
  const period = periods && (periods.find((p) => p.id === id) ?? periods.find((p) => p.start <= today && today <= p.end) ?? periods.at(-1));
  const load = useCallback(async () => {
    if (!period) return;
    try {
      setPlan(await api.plan(period.id));
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, [period]);
  useEffect(() => void load(), [load]);
  useLive(
    period ? ["tasks"] : [],
    () => void load(),
    () => void load(),
  );

  if (periods === null) return error ? <p role="alert">{error}</p> : null;
  if (!period)
    return (
      <>
        <div className="page-head">
          <div>
            <h1>Planning</h1>
            <p className="sub">Periods are named stretches of time (quarters, cycles) that tasks target. There are none yet.</p>
          </div>
        </div>
        {me.admin ? <AddPeriod periods={periods} onAdded={loadPeriods} /> : <p className="muted">An admin adds the first period.</p>}
      </>
    );
  const i = periods.indexOf(period);
  const prev = periods[i - 1];
  const next = periods[i + 1];
  const length = Math.round((utc(period.end) - utc(period.start)) / day) + 1;
  const week = Math.floor((utc(today) - utc(period.start)) / (7 * day)) + 1;
  const weeks = Math.ceil(length / 7);

  return (
    <>
      <div className="page-head">
        <div>
          <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
            <button
              type="button"
              className="btn btn-icon"
              aria-label="Previous period"
              disabled={!prev}
              onClick={() => prev && go(href({ name: "planning", id: prev.id }))}
            >
              <ChevronLeft className="ic" />
            </button>
            <h1 style={{ margin: 0 }}>{period.name}</h1>
            <button
              type="button"
              className="btn btn-icon"
              aria-label="Next period"
              disabled={!next}
              onClick={() => next && go(href({ name: "planning", id: next.id }))}
            >
              <ChevronRight className="ic" />
            </button>
          </div>
          <p className="sub">
            {fmt(period.start)} – {fmt(period.end, true)}
            {week >= 1 && week <= weeks && ` · week ${week} of ${weeks}`}
            {period.started
              ? ` · plan recorded at the start, ${fmt(period.started.slice(0, 10))}, for “planned vs. delivered”`
              : period.start > today
                ? ` · the plan is recorded when the period starts`
                : ` · no plan recorded at the start yet`}
          </p>
        </div>
        <div className="actions">
          {me.admin && period.start <= today && (
            <button
              type="button"
              className="btn"
              title="Record which tasks target the period now, for “planned vs. delivered”"
              onClick={() =>
                api.takePeriodStart(period.id).then(
                  () => void loadPeriods(),
                  (e: Error) => setError(e.message),
                )
              }
            >
              {period.started ? "Retake start record" : "Record plan now"}
            </button>
          )}
          {me.admin && !next && <AddPeriod periods={periods} onAdded={loadPeriods} compact />}
        </div>
      </div>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      {plan && <PlanBody plan={plan} period={period} reload={load} />}
    </>
  );
}

function PlanBody({ plan, period, reload }: { plan: Plan; period: Period; reload: () => void }) {
  const { projects, types, statuses } = useCatalog();
  const typeOf = useMemo(() => byId(types), [types]);
  const statusOf = useMemo(() => byId(statuses), [statuses]);
  const tasks = plan.tasks ?? [];
  const late = new Set(plan.late ?? []);
  const name = useNames(tasks.map((t) => t.assigneeId).filter(Boolean));
  const [drop, setDrop] = useState(false);
  const [error, setError] = useState("");

  const patch = async (t: Task | string, body: { periodId?: string; start?: string; due?: string }) => {
    try {
      await api.update(typeof t === "string" ? t : t.id, body);
      setError("");
      reload();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const loads = plan.projects ?? [];
  const byProject = new Map<string, Task[]>();
  for (const t of tasks) byProject.set(t.projectId, [...(byProject.get(t.projectId) ?? []), t]);

  return (
    <>
      <div style={{ display: "flex", alignItems: "baseline", gap: 8, marginBottom: 8 }}>
        <h2 style={{ fontSize: 13, fontWeight: 650, margin: 0 }}>Committed against usual throughput</h2>
        <span className="muted" style={{ fontSize: 12 }}>
          advisory: nothing is blocked
        </span>
      </div>
      {loads.length === 0 ? (
        <p className="muted" style={{ marginBottom: 20 }}>
          No task targets this period yet. Add some from the backlog.
        </p>
      ) : (
        <div className="cap" aria-label="Capacity, advisory">
          {loads.map((l) => {
            const p = projects.find((x) => x.id === l.projectId);
            const share = l.capacity > 0 ? l.committed / l.capacity : 0;
            const over = l.capacity > 0 && l.committed > l.capacity;
            return (
              <div key={l.projectId} className={over ? "cap-card over" : "cap-card"}>
                <div className="cap-top">
                  <span className="proj" style={{ background: projectColour(l.projectId) }}>
                    {p?.key.slice(0, 3)}
                  </span>
                  {p?.name}
                  <span className="cap-num">
                    {pts(l.committed)}{" "}
                    <span className="muted" style={{ fontWeight: 500 }}>
                      {l.capacity > 0 ? `of ~${Math.round(l.capacity)} pts` : "pts"}
                    </span>
                  </span>
                </div>
                <div className="cap-bar" role="img" aria-label={l.capacity > 0 ? `${Math.round(share * 100)}% of usual throughput` : "no throughput history"}>
                  <i style={{ width: `${Math.min(100, l.capacity > 0 ? share * 100 : 0)}%` }} />
                </div>
                <div className="cap-note">
                  {l.capacity === 0 ? (
                    "No finished work in earlier periods to compare with"
                  ) : over ? (
                    <>
                      <span className="flag">{pts(l.committed - l.capacity)} points over</span> usual throughput
                    </>
                  ) : (
                    `${pts(l.done)} of ${pts(l.committed)} points done`
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      <div className="plan-wrap">
        <div
          className={drop ? "tbl-wrap drop-on" : "tbl-wrap"}
          onDragOver={(e) => (e.preventDefault(), setDrop(true))}
          onDragLeave={() => setDrop(false)}
          onDrop={(e) => {
            e.preventDefault();
            setDrop(false);
            const id = e.dataTransfer.getData("text/x-task");
            if (id) void patch(id, { periodId: period.id });
          }}
        >
          <table className="tbl">
            <thead>
              <tr>
                <th>Task</th>
                <th>Assignee</th>
                <th>Estimate</th>
                <th>Start</th>
                <th>Due</th>
                <th>Status</th>
                <th aria-label="Remove" />
              </tr>
            </thead>
            <tbody>
              {tasks.length === 0 && (
                <tr>
                  <td colSpan={7} className="muted" style={{ height: 80, textAlign: "center" }}>
                    Drag tasks here from the backlog
                  </td>
                </tr>
              )}
              {[...byProject].map(([pid, list]) => {
                const p = projects.find((x) => x.id === pid);
                const sum = list.reduce((n, t) => n + t.estimate, 0);
                return [
                  <tr key={pid}>
                    <td colSpan={7} style={{ background: "var(--bg)", height: 34 }}>
                      <div className="tcell">
                        <span className="proj" style={{ background: projectColour(pid) }}>
                          {p?.key.slice(0, 3)}
                        </span>
                        <b style={{ fontWeight: 650 }}>{p?.name}</b>
                        <span className="muted" style={{ fontSize: 12 }}>
                          {list.length} {list.length === 1 ? "task" : "tasks"} · {pts(sum)} points
                        </span>
                      </div>
                    </td>
                  </tr>,
                  ...list.map((t) => (
                    <tr key={t.id}>
                      <td>
                        <div className="tcell">
                          <TypeIcon type={typeOf.get(t.typeId)} />
                          <span className="key">{t.key}</span>
                          <a className="title" href={peekHref(t.key)}>
                            {t.title}
                          </a>
                          {t.blockers > 0 && <span className="hint-blocked">blocked by {t.blockers}</span>}
                        </div>
                      </td>
                      <td>{t.assigneeId ? <Avatar id={t.assigneeId} name={name(t.assigneeId)} /> : <span className="muted">—</span>}</td>
                      <td className="num">{t.size || pts(t.estimate)}</td>
                      <td>
                        <DateCell value={t.start} label={`Start of ${t.key}`} onChange={(v) => patch(t, { start: v })} />
                      </td>
                      <td>
                        <DateCell value={t.due} label={`Due date of ${t.key}`} onChange={(v) => patch(t, { due: v })} />
                        {late.has(t.id) && (
                          <span className="flag" title="Due after the period ends">
                            after {fmt(period.end)}
                          </span>
                        )}
                      </td>
                      <td>
                        <span className="status">
                          <span className={`st ${statusIcon(t.category)}`} />
                          {statusOf.get(t.statusId)?.name}
                        </span>
                      </td>
                      <td style={{ width: 40 }}>
                        <button
                          type="button"
                          className="btn btn-ghost btn-icon"
                          aria-label={`Take ${t.key} out of ${period.name}`}
                          onClick={() => patch(t, { periodId: "" })}
                        >
                          <X className="ic" />
                        </button>
                      </td>
                    </tr>
                  )),
                ];
              })}
            </tbody>
          </table>
        </div>
        <Backlog period={period} version={tasks.length} onAdd={(t) => patch(t, { periodId: period.id })} />
      </div>
    </>
  );
}

// DateCell edits a date in place; empty clears it.
function DateCell({ value, label, onChange }: { value: string; label: string; onChange: (v: string) => void }) {
  return (
    <input
      type="date"
      className="date date-input"
      data-empty={value ? undefined : ""}
      aria-label={label}
      defaultValue={value}
      key={value}
      onBlur={(e) => e.target.value !== value && onChange(e.target.value)}
      onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
    />
  );
}

// Backlog lists open tasks with no period; drag one into the table or
// press its add button.
function Backlog({ period, version, onAdd }: { period: Period; version: number; onAdd: (t: Task) => void }) {
  const { types } = useCatalog();
  const typeOf = useMemo(() => byId(types), [types]);
  const [q, setQ] = useState("");
  const [tasks, setTasks] = useState<Task[]>([]);
  useEffect(() => {
    let live = true;
    const timer = window.setTimeout(async () => {
      const parts = [leaf("period", ""), leaf("category", "todo", "in_progress", "blocked")];
      if (q.trim()) parts.push(leaf("text", q.trim()));
      const found = await api.query({ filter: and(...parts), limit: 200 }).catch(() => []);
      if (live) setTasks(found);
    }, 150);
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [q, version]);
  return (
    <aside className="backlog" aria-label="Backlog">
      <div style={{ padding: "12px 14px", borderBottom: "1px solid var(--line)" }}>
        <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
          <h2 style={{ fontSize: 14, fontWeight: 650, margin: 0 }}>Backlog</h2>
          <span className="muted" style={{ fontSize: 12 }}>
            {tasks.length === 200 ? "200+" : tasks.length} open {tasks.length === 1 ? "task" : "tasks"} with no period
          </span>
        </div>
        <input
          className="input"
          style={{ marginTop: 10 }}
          placeholder="Filter the backlog"
          aria-label="Filter the backlog"
          value={q}
          onChange={(e) => setQ(e.target.value)}
        />
      </div>
      <div className="backlog-list">
        {tasks.map((t) => (
          <div key={t.id} className="row" draggable onDragStart={(e) => e.dataTransfer.setData("text/x-task", t.id)}>
            <span className="grip" aria-hidden="true">
              ⋮⋮
            </span>
            <TypeIcon type={typeOf.get(t.typeId)} />
            <span className="key">{t.key}</span>
            <a className="title" href={peekHref(t.key)}>
              {t.title}
            </a>
            <span className="est">{t.size || pts(t.estimate)}</span>
            <button type="button" className="btn btn-ghost btn-icon" aria-label={`Add ${t.key} to ${period.name}`} onClick={() => onAdd(t)}>
              <Plus className="ic" />
            </button>
          </div>
        ))}
      </div>
    </aside>
  );
}

// AddPeriod adds the next period, by default as long as the last one and
// starting the day after it.
export function AddPeriod({ periods, onAdded, compact }: { periods: Period[]; onAdded: () => void; compact?: boolean }) {
  const last = periods.at(-1);
  const [first, setFirst] = useState(iso(Date.now()));
  const start = last ? iso(utc(last.end) + day) : first;
  const len = last ? utc(last.end) - utc(last.start) : 90 * day;
  const [open, setOpen] = useState(!compact);
  const [name, setName] = useState("");
  const [end, setEnd] = useState(iso(utc(start) + len));
  useEffect(() => setEnd(iso(utc(start) + len)), [start, len]);
  const [error, setError] = useState("");
  if (!open)
    return (
      <button type="button" className="btn" onClick={() => setOpen(true)}>
        <Plus className="ic" />
        Next period
      </button>
    );
  return (
    <form
      className="quick period-form"
      onSubmit={async (e) => {
        e.preventDefault();
        try {
          await api.createPeriod({ name, start, end });
          periodCache = null;
          setName("");
          setOpen(!compact);
          onAdded();
        } catch (err) {
          setError((err as Error).message);
        }
      }}
    >
      <input
        className="input"
        required
        autoFocus={compact}
        placeholder="Name, e.g. Q1 2027"
        aria-label="Period name"
        value={name}
        onChange={(e) => setName(e.target.value)}
      />
      {last ? (
        <span className="muted">{fmt(start, true)} to</span>
      ) : (
        <>
          <input className="input" type="date" required aria-label="First day" value={first} onChange={(e) => setFirst(e.target.value)} />
          <span className="muted">to</span>
        </>
      )}
      <input className="input" type="date" required aria-label="Last day" min={start} value={end} onChange={(e) => setEnd(e.target.value)} />
      <button type="submit" className="btn btn-primary">
        Add period
      </button>
      {error && (
        <span role="alert" className="form-error">
          {error}
        </span>
      )}
    </form>
  );
}

let periodCache: Promise<Period[]> | null = null;

// forgetPeriods drops the cached list after a change elsewhere.
export function forgetPeriods() {
  periodCache = null;
}

// usePeriods loads the periods once per page load, for pickers.
export function usePeriods(): Period[] {
  const [list, setList] = useState<Period[]>([]);
  useEffect(() => {
    periodCache ??= api.periods().catch(() => []);
    let live = true;
    void periodCache.then((l) => live && setList(l));
    return () => {
      live = false;
    };
  }, []);
  return list;
}

// PeriodRail is the task page's period, start and due rows.
export function PeriodRail({
  task,
  editable,
  onSave,
}: {
  task: Task;
  editable: boolean;
  onSave: (p: { periodId?: string; start?: string; due?: string }) => void;
}) {
  const periods = usePeriods();
  if (periods.length === 0 && !task.periodId) return null;
  const p = periods.find((x) => x.id === task.periodId);
  const late = p && task.due && task.due > p.end;
  return (
    <>
      <span className="label">Period</span>
      <span className="val">
        {editable ? (
          <select className="inline-input" aria-label="Target period" value={task.periodId} onChange={(e) => onSave({ periodId: e.target.value })}>
            <option value="">None</option>
            {periods.map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
          </select>
        ) : (
          (p?.name ?? <span className="muted">None</span>)
        )}
      </span>
      <span className="label rail-more">Start</span>
      <span className="val rail-more">
        {editable ? (
          <DateCell value={task.start} label="Planned start" onChange={(start) => onSave({ start })} />
        ) : (
          task.start || <span className="muted">None</span>
        )}
      </span>
      <span className="label rail-more">Due</span>
      <span className="val rail-more">
        {editable ? <DateCell value={task.due} label="Due date" onChange={(due) => onSave({ due })} /> : task.due || <span className="muted">None</span>}
        {late && <span className="flag">after {fmt(p.end)}</span>}
      </span>
    </>
  );
}
