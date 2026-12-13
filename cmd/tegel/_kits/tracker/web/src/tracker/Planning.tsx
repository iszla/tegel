import { useCallback, useEffect, useMemo, useState } from "react";
import { Plural, Trans, useLingui } from "@lingui/react/macro";
import { ChevronLeft, ChevronRight, Plus, X } from "lucide-react";
import { and, api, leaf, type Period, type Plan, type Task } from "./api";
import { Avatar, TypeIcon } from "./bits";
import { byId, useCatalog } from "./catalog";
import { useEvents } from "../workspace";
import { go, href, peekHref } from "./nav";
import { useNames } from "./people";
import { projectColour } from "./colours";
import { statusIcon } from "./Status";
import { useWords } from "./words";

const day = 86_400_000;
const utc = (d: string) => Date.parse(`${d}T00:00:00Z`);
const iso = (ms: number) => new Date(ms).toISOString().slice(0, 10);

// Planning is one period: capacity against committed points per project,
// the targeted tasks with inline start and due dates, and the backlog of
// tasks with no period. Periods are back to back; admins add the next one.
export function Planning({ params: { id } }: { params: Record<string, string> }) {
  const { t } = useLingui();
  const words = useWords();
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
  useEvents(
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
            <h1>
              <Trans>Planning</Trans>
            </h1>
            <p className="sub">
              <Trans>A period is a stretch of time, such as a quarter, that tasks are planned for. There are none yet.</Trans>
            </p>
          </div>
        </div>
        {me.admin ? (
          <AddPeriod periods={periods} onAdded={loadPeriods} />
        ) : (
          <p className="muted">
            <Trans>An owner adds the first period.</Trans>
          </p>
        )}
      </>
    );
  const i = periods.indexOf(period);
  const prev = periods[i - 1];
  const next = periods[i + 1];
  const length = Math.round((utc(period.end) - utc(period.start)) / day) + 1;
  const week = Math.floor((utc(today) - utc(period.start)) / (7 * day)) + 1;
  const weeks = Math.ceil(length / 7);
  const started = period.started && words.day(period.started.slice(0, 10));

  return (
    <>
      <div className="page-head">
        <div>
          <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
            <button type="button" className="btn btn-icon" aria-label={t`Previous period`} disabled={!prev} onClick={() => prev && go(href({ name: "planning", id: prev.id }))}>
              <ChevronLeft className="ic" />
            </button>
            <h1 style={{ margin: 0 }}>{period.name}</h1>
            <button type="button" className="btn btn-icon" aria-label={t`Next period`} disabled={!next} onClick={() => next && go(href({ name: "planning", id: next.id }))}>
              <ChevronRight className="ic" />
            </button>
          </div>
          <p className="sub">
            {[
              words.range(period.start, period.end),
              week >= 1 && week <= weeks && t`week ${week} of ${weeks}`,
              started
                ? t`plan recorded ${started}, for “planned and delivered”`
                : period.start > today
                  ? t`the plan is recorded when the period starts`
                  : t`no plan recorded at the start yet`,
            ]
              .filter(Boolean)
              .join(" · ")}
          </p>
        </div>
        <div className="actions">
          {me.admin && period.start <= today && (
            <button
              type="button"
              className="btn"
              title={t`Record what is planned for the period now, for “planned and delivered”`}
              onClick={() =>
                api.takePeriodStart(period.id).then(
                  () => void loadPeriods(),
                  (e: Error) => setError(e.message),
                )
              }
            >
              {period.started ? t`Retake start record` : t`Record plan now`}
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
  const { t } = useLingui();
  const words = useWords();
  const { projects, types, statuses } = useCatalog();
  const typeOf = useMemo(() => byId(types), [types]);
  const statusOf = useMemo(() => byId(statuses), [statuses]);
  const tasks = plan.tasks ?? [];
  const late = new Set(plan.late ?? []);
  const name = useNames(tasks.map((x) => x.assigneeId).filter(Boolean));
  const [drop, setDrop] = useState(false);
  const [error, setError] = useState("");

  const patch = async (x: Task | string, body: { periodId?: string; start?: string; due?: string }) => {
    try {
      await api.update(typeof x === "string" ? x : x.id, body);
      setError("");
      reload();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const loads = plan.projects ?? [];
  const byProject = new Map<string, Task[]>();
  for (const x of tasks) byProject.set(x.projectId, [...(byProject.get(x.projectId) ?? []), x]);

  return (
    <>
      <div style={{ display: "flex", alignItems: "baseline", gap: 8, marginBottom: 8 }}>
        <h2 style={{ fontSize: 13, fontWeight: 650, margin: 0 }}>
          <Trans>Planned against what usually gets done</Trans>
        </h2>
        <span className="muted" style={{ fontSize: 12 }}>
          <Trans>as a guide: you can plan more</Trans>
        </span>
      </div>
      {loads.length === 0 ? (
        <p className="muted" style={{ marginBottom: 20 }}>
          <Trans>Nothing is planned for this period yet. Add tasks from the backlog.</Trans>
        </p>
      ) : (
        <div className="cap" aria-label={t`Capacity, as a guide`}>
          {loads.map((l) => {
            const p = projects.find((x) => x.id === l.projectId);
            const share = l.capacity > 0 ? l.committed / l.capacity : 0;
            const over = l.capacity > 0 && l.committed > l.capacity;
            const usual = words.points(Math.round(l.capacity));
            const percent = Math.round(share * 100);
            const done = words.num(l.done);
            const committed = words.points(l.committed);
            const extra = words.points(l.committed - l.capacity);
            return (
              <div key={l.projectId} className={over ? "cap-card over" : "cap-card"}>
                <div className="cap-top">
                  <span className="proj" style={{ background: projectColour(l.projectId) }}>
                    {p?.key.slice(0, 2)}
                  </span>
                  {p?.name}
                  <span className="cap-num">
                    {l.capacity > 0 ? words.num(l.committed) : committed}{" "}
                    {l.capacity > 0 && (
                      <span className="muted" style={{ fontWeight: 500 }}>
                        <Trans>of about {usual}</Trans>
                      </span>
                    )}
                  </span>
                </div>
                <div className="cap-bar" role="img" aria-label={l.capacity > 0 ? t`${percent}% of what usually gets done` : t`nothing to compare with`}>
                  <i style={{ width: `${Math.min(100, l.capacity > 0 ? share * 100 : 0)}%` }} />
                </div>
                <div className="cap-note">
                  {l.capacity === 0 ? (
                    t`No finished work in earlier periods to compare with`
                  ) : over ? (
                    <Trans>
                      <span className="flag">{extra} more</span> than usually gets done
                    </Trans>
                  ) : (
                    t`${done} of ${committed} done`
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
                <th>
                  <Trans>Task</Trans>
                </th>
                <th>
                  <Trans>Assignee</Trans>
                </th>
                <th>
                  <Trans>Estimate</Trans>
                </th>
                <th>
                  <Trans>Start</Trans>
                </th>
                <th>
                  <Trans context="a task">Due</Trans>
                </th>
                <th>
                  <Trans>Status</Trans>
                </th>
                <th aria-label={t`Remove`} />
              </tr>
            </thead>
            <tbody>
              {tasks.length === 0 && (
                <tr>
                  <td colSpan={7} className="muted" style={{ height: 80, textAlign: "center" }}>
                    <Trans>Drag tasks here from the backlog</Trans>
                  </td>
                </tr>
              )}
              {[...byProject].map(([pid, list]) => {
                const p = projects.find((x) => x.id === pid);
                const sum = list.reduce((n, x) => n + x.estimate, 0);
                return [
                  <tr key={pid}>
                    <td colSpan={7} style={{ background: "var(--bg)", height: 34 }}>
                      <div className="tcell">
                        <span className="proj" style={{ background: projectColour(pid) }}>
                          {p?.key.slice(0, 2)}
                        </span>
                        <b style={{ fontWeight: 650 }}>{p?.name}</b>
                        <span className="muted" style={{ fontSize: 12 }}>
                          {words.tasks(list.length)} · {words.points(sum)}
                        </span>
                      </div>
                    </td>
                  </tr>,
                  ...list.map((x) => (
                    <tr key={x.id}>
                      <td>
                        <div className="tcell">
                          <TypeIcon type={typeOf.get(x.typeId)} />
                          <span className="key">{x.key}</span>
                          <a className="title" href={peekHref(x.key)}>
                            {x.title}
                          </a>
                          {x.blockers > 0 && (
                            <span className="hint-blocked">
                              <Trans>blocked by {x.blockers}</Trans>
                            </span>
                          )}
                        </div>
                      </td>
                      <td>{x.assigneeId ? <Avatar id={x.assigneeId} name={name(x.assigneeId)} /> : <span className="muted">—</span>}</td>
                      <td className="num">{x.size || (x.estimate ? words.num(x.estimate) : "")}</td>
                      <td>
                        <DateCell value={x.start} label={t`Start of ${x.key}`} onChange={(v) => patch(x, { start: v })} />
                      </td>
                      <td>
                        <DateCell value={x.due} label={t`Due date of ${x.key}`} onChange={(v) => patch(x, { due: v })} />
                        {late.has(x.id) && (
                          <span className="flag" title={t`Due after the period ends`}>
                            <Trans>after {words.day(period.end)}</Trans>
                          </span>
                        )}
                      </td>
                      <td>
                        <span className="status" title={statusOf.get(x.statusId)?.name}>
                          <span className={`st ${statusIcon(x.category)}`} />
                          <span className="status-name">{statusOf.get(x.statusId)?.name}</span>
                        </span>
                      </td>
                      <td style={{ width: 40 }}>
                        <button type="button" className="btn btn-ghost btn-icon" aria-label={t`Take ${x.key} out of ${period.name}`} onClick={() => patch(x, { periodId: "" })}>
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
        <Backlog period={period} version={tasks.length} onAdd={(x) => patch(x, { periodId: period.id })} />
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
  const { t } = useLingui();
  const words = useWords();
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
    <aside className="backlog" aria-label={t`Backlog`}>
      <div style={{ padding: "12px 14px", borderBottom: "1px solid var(--line)" }}>
        <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
          <h2 style={{ fontSize: 14, fontWeight: 650, margin: 0 }}>
            <Trans>Backlog</Trans>
          </h2>
          <span className="muted" style={{ fontSize: 12 }}>
            {tasks.length === 200 ? <Trans>more than 200 open with no period</Trans> : <Plural value={tasks.length} one="# open with no period" other="# open with no period" />}
          </span>
        </div>
        <input
          className="input"
          style={{ marginTop: 10 }}
          placeholder={t`Filter the backlog`}
          aria-label={t`Filter the backlog`}
          value={q}
          onChange={(e) => setQ(e.target.value)}
        />
      </div>
      <div className="backlog-list">
        {tasks.map((x) => (
          <div key={x.id} className="row" draggable onDragStart={(e) => e.dataTransfer.setData("text/x-task", x.id)}>
            <span className="grip" aria-hidden="true">
              ⋮⋮
            </span>
            <TypeIcon type={typeOf.get(x.typeId)} />
            <span className="key">{x.key}</span>
            <a className="title" href={peekHref(x.key)}>
              {x.title}
            </a>
            {(x.size || x.estimate > 0) && <span className="est">{x.size || words.num(x.estimate)}</span>}
            <button type="button" className="btn btn-ghost btn-icon" aria-label={t`Add ${x.key} to ${period.name}`} onClick={() => onAdd(x)}>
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
  const { t } = useLingui();
  const words = useWords();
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
        <Trans>Next period</Trans>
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
        placeholder={t`Name, such as Q1 2027`}
        aria-label={t`Period name`}
        value={name}
        onChange={(e) => setName(e.target.value)}
      />
      {last ? (
        <span className="muted">{words.day(start)} –</span>
      ) : (
        <>
          <input className="input" type="date" required aria-label={t`First day`} value={first} onChange={(e) => setFirst(e.target.value)} />
          <span className="muted">–</span>
        </>
      )}
      <input className="input" type="date" required aria-label={t`Last day`} min={start} value={end} onChange={(e) => setEnd(e.target.value)} />
      <button type="submit" className="btn btn-primary">
        <Trans>Add period</Trans>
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
export function PeriodRail({ task, editable, onSave }: { task: Task; editable: boolean; onSave: (p: { periodId?: string; start?: string; due?: string }) => void }) {
  const { t } = useLingui();
  const words = useWords();
  const periods = usePeriods();
  if (periods.length === 0 && !task.periodId) return null;
  const p = periods.find((x) => x.id === task.periodId);
  const late = p && task.due && task.due > p.end;
  return (
    <>
      <span className="label">
        <Trans>Period</Trans>
      </span>
      <span className="val">
        {editable ? (
          <select className="inline-input" aria-label={t`Target period`} value={task.periodId} onChange={(e) => onSave({ periodId: e.target.value })}>
            <option value="">
              <Trans>None</Trans>
            </option>
            {periods.map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
          </select>
        ) : (
          (p?.name ?? (
            <span className="muted">
              <Trans>None</Trans>
            </span>
          ))
        )}
      </span>
      <span className="label rail-more">
        <Trans>Start</Trans>
      </span>
      <span className="val rail-more">
        {editable ? (
          <DateCell value={task.start} label={t`Planned start`} onChange={(start) => onSave({ start })} />
        ) : (
          (task.start && words.day(task.start)) || (
            <span className="muted">
              <Trans context="a date">None</Trans>
            </span>
          )
        )}
      </span>
      <span className="label rail-more">
        <Trans context="a task">Due</Trans>
      </span>
      <span className="val rail-more">
        {editable ? (
          <DateCell value={task.due} label={t`Due date`} onChange={(due) => onSave({ due })} />
        ) : (
          (task.due && words.day(task.due)) || (
            <span className="muted">
              <Trans context="a date">None</Trans>
            </span>
          )
        )}
        {late && (
          <span className="flag">
            <Trans>after {words.day(p.end)}</Trans>
          </span>
        )}
      </span>
    </>
  );
}
