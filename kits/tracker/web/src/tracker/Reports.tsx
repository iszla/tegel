import { useEffect, useMemo, useState, type ReactNode } from "react";
import { and, api, leaf, type Filter } from "./api";
import { Bars, Dots, Legend, Lines, StackedArea, type Series } from "./Charts";
import { useCatalog } from "./catalog";
import { go, href, peekHref, tenantPrefix } from "./nav";
import { useNames } from "./people";
import { usePeriods } from "./Planning";
import type { AgingDto, CompletionDto, FlowDayDto, PeriodResultDto, WorklogDto } from "../client";

export const reportKinds = [
  { id: "flow", group: "Flow", name: "Cumulative flow" },
  { id: "cycle", group: "Flow", name: "Cycle and lead time" },
  { id: "aging", group: "Flow", name: "Aging work in progress" },
  { id: "burnup", group: "Delivery", name: "Burn-up" },
  { id: "throughput", group: "Delivery", name: "Throughput" },
  { id: "planned", group: "Delivery", name: "Planned vs. delivered" },
  { id: "worklogs", group: "Time", name: "Worklogs" },
] as const;
type Kind = (typeof reportKinds)[number]["id"];

const cats = [
  { id: "done", name: "Done", colour: "var(--c-done)" },
  { id: "blocked", name: "Blocked", colour: "var(--c-blocked)" },
  { id: "in_progress", name: "In progress", colour: "var(--c-prog)" },
  { id: "todo", name: "To do", colour: "var(--c-todo)" },
];
const day = 86_400_000;
const iso = (ms: number) => new Date(ms).toISOString().slice(0, 10);
const short = (d: string) => new Date(`${d}T00:00:00Z`).toLocaleDateString(undefined, { day: "numeric", month: "short", timeZone: "UTC" });
const tasks = (n: number) => `${fmt(n)} ${n === 1 ? "task" : "tasks"}`;
const fmt = (n: number) => (Math.round(n * 10) / 10).toLocaleString();
const quantile = (xs: number[], q: number) => {
  if (xs.length === 0) return 0;
  const s = [...xs].sort((a, b) => a - b);
  return s[Math.min(s.length - 1, Math.floor(q * (s.length - 1) + 0.5))];
};

type Scope = { project: string; dates: string; workOnly: boolean };

// Reports: a report list on the left and a shared scope (project, dates,
// work items or everything). Every report has a line on how to read it,
// a table view and CSV.
export function Reports({ kind = "flow" }: { kind?: string }) {
  const { projects, types } = useCatalog();
  const periods = usePeriods();
  const [scope, setScope] = useState<Scope>({ project: "", dates: "90", workOnly: true });
  const today = iso(Date.now());
  const period = periods.find((p) => p.id === scope.dates);
  const from = period ? period.start : iso(Date.now() - (Number(scope.dates) - 1) * day);
  const to = period ? (period.end < today ? period.end : today) : today;
  const filter = useMemo<Filter>(() => {
    const parts: Filter[] = [];
    if (scope.project) parts.push(leaf("project", scope.project));
    const planning = types.filter((t) => t.planning).map((t) => t.id);
    if (scope.workOnly && planning.length) parts.push({ op: "not", children: [leaf("type", ...planning)] });
    return parts.length === 0 ? {} : parts.length === 1 ? parts[0] : and(...parts);
  }, [scope, types]);
  const k = (reportKinds.find((r) => r.id === kind)?.id ?? "flow") as Kind;
  const p = projects.find((x) => x.id === scope.project);

  return (
    <>
      <div className="page-head">
        <div>
          <h1>Reports</h1>
          <p className="sub">
            {p ? p.name : "All projects you can see"}
            {scope.workOnly ? ", work items (no initiatives or epics)" : ""}, {short(from)} – {short(to)}
          </p>
        </div>
        <div className="actions rep-scope">
          <select className="chip" aria-label="Project" value={scope.project} onChange={(e) => setScope({ ...scope, project: e.target.value })}>
            <option value="">All projects</option>
            {projects.map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
          </select>
          <select className="chip" aria-label="Dates" value={scope.dates} onChange={(e) => setScope({ ...scope, dates: e.target.value })}>
            <option value="30">Last 30 days</option>
            <option value="90">Last 90 days</option>
            <option value="365">Last year</option>
            {periods.map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
          </select>
          <label className="check">
            <input type="checkbox" checked={scope.workOnly} onChange={(e) => setScope({ ...scope, workOnly: e.target.checked })} /> Work items only
          </label>
        </div>
      </div>
      <div className="rep">
        <nav className="rep-nav" aria-label="Reports">
          {reportKinds.map((r, i) => (
            <span key={r.id} style={{ display: "contents" }}>
              {(i === 0 || reportKinds[i - 1].group !== r.group) && <div className="label">{r.group}</div>}
              <a
                href={href({ name: "reports", kind: r.id })}
                className={k === r.id ? "on" : undefined}
                aria-current={k === r.id ? "page" : undefined}
                onClick={(e) => (e.preventDefault(), go(href({ name: "reports", kind: r.id })))}
              >
                {r.name}
              </a>
            </span>
          ))}
        </nav>
        <div>
          {(k === "flow" || k === "burnup") && <FlowReport key={k} kind={k} filter={filter} from={from} to={to} />}
          {(k === "cycle" || k === "throughput") && <CompletionReport key={k} kind={k} filter={filter} from={from} to={to} />}
          {k === "aging" && <AgingReport filter={filter} />}
          {k === "planned" && <PlannedReport filter={filter} />}
          {k === "worklogs" && <WorklogReport project={scope.project} from={from} to={to} />}
        </div>
      </div>
    </>
  );
}

function useReport<T>(load: () => Promise<T>, deps: unknown[]): [T | null, string] {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    let live = true;
    setData(null);
    load().then(
      (d) => live && (setData(d), setError("")),
      (e: Error) => live && setError(e.message),
    );
    return () => {
      live = false;
    };
  }, deps);
  return [data, error];
}

// Card is a report: title, how to read it, chart or table, CSV.
function Card(props: {
  title: string;
  read: string;
  chart: ReactNode;
  table: { head: string[]; rows: (string | number)[][] };
  csv: string;
  legend?: ReactNode;
  error?: string;
}) {
  const [view, setView] = useState<"chart" | "table">("chart");
  const download = () => {
    const esc = (v: string | number) => {
      const s = String(v);
      const safe = /^[=+\-@\t\r]/.test(s) ? `'${s}` : s;
      return /[",\n]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe;
    };
    const text = [props.table.head, ...props.table.rows].map((r) => r.map(esc).join(",")).join("\n") + "\n";
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([text], { type: "text/csv" }));
    a.download = `${props.csv}.csv`;
    a.click();
    URL.revokeObjectURL(a.href);
  };
  return (
    <section className="chart-card chart">
      <div className="chart-head">
        <div>
          <h2>{props.title}</h2>
          <p>{props.read}</p>
        </div>
        <div className="actions" style={{ marginLeft: "auto" }}>
          <div className="seg" role="group" aria-label="View">
            <button type="button" className={view === "chart" ? "on" : ""} aria-pressed={view === "chart"} onClick={() => setView("chart")}>
              Chart
            </button>
            <button type="button" className={view === "table" ? "on" : ""} aria-pressed={view === "table"} onClick={() => setView("table")}>
              Table
            </button>
          </div>
          <button type="button" className="btn" onClick={download} disabled={props.table.rows.length === 0}>
            CSV
          </button>
        </div>
      </div>
      {props.error ? (
        <p role="alert" className="form-error">
          {props.error}
        </p>
      ) : view === "chart" ? (
        <>
          {props.legend}
          {props.chart}
        </>
      ) : (
        <div style={{ maxHeight: 420, overflow: "auto", marginTop: 8 }}>
          <table className="tbl">
            <thead>
              <tr>
                {props.table.head.map((h) => (
                  <th key={h}>{h}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {props.table.rows.map((r, i) => (
                <tr key={i}>
                  {r.map((c, j) => (
                    <td key={j} className={typeof c === "number" ? "num" : undefined}>
                      {typeof c === "number" ? fmt(c) : c}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

function Stats({ items }: { items: { label: string; value: string; note: string }[] }) {
  return (
    <div className="stat-row">
      {items.map((s) => (
        <div key={s.label} className="stat">
          <span className="muted">{s.label}</span>
          <b>{s.value}</b>
          <span className="muted">{s.note}</span>
        </div>
      ))}
    </div>
  );
}

function FlowReport({ kind, filter, from, to }: { kind: "flow" | "burnup"; filter: Filter; from: string; to: string }) {
  const [days, error] = useReport(() => api.reportFlow({ filter, from, to }), [JSON.stringify(filter), from, to]);
  const list = (days ?? []) as FlowDayDto[];
  const usePoints = list.some((d) => Object.values(d.points ?? {}).some((v) => v > 0));
  const unit = usePoints ? "pts" : "tasks";
  const val = (d: FlowDayDto, c: string) => (usePoints ? (d.points?.[c] ?? 0) : (d.count?.[c] ?? 0));
  // Long ranges show one point a week (the last day of each).
  const shown = list.length > 45 ? list.filter((_, i) => (list.length - 1 - i) % 7 === 0) : list;
  const labels = shown.map((d) => short(d.day));
  const first = list[0];
  const last = list[list.length - 1];
  const total = (d?: FlowDayDto) => (d ? cats.reduce((s, c) => s + val(d, c.id), 0) : 0);
  const wip = (d?: FlowDayDto) => (d ? val(d, "in_progress") + val(d, "blocked") : 0);

  if (kind === "flow") {
    const series: Series[] = cats.map((c) => ({ name: c.name, colour: c.colour, values: shown.map((d) => val(d, c.id)) }));
    return (
      <>
        <Stats
          items={[
            {
              label: "Done in the range",
              value: `${fmt(val(last ?? ({} as FlowDayDto), "done") - val(first ?? ({} as FlowDayDto), "done"))} ${unit}`,
              note: `${short(from)} to ${short(to)}`,
            },
            { label: "Work in progress, now", value: `${fmt(wip(last))} ${unit}`, note: `peak ${fmt(Math.max(0, ...list.map(wip)))}` },
            { label: "Blocked, now", value: `${fmt(last ? val(last, "blocked") : 0)} ${unit}`, note: "in a blocked status" },
          ]}
        />
        <Card
          title="Cumulative flow"
          read={`${usePoints ? "Points" : "Tasks"} in each status category at the end of each ${shown === list ? "day" : "week"}. A widening "In progress" band means work is piling up; a flat "Done" band means nothing is finishing.`}
          legend={<Legend series={[...cats].reverse()} />}
          chart={<StackedArea series={series} labels={labels} unit={unit} label={`Cumulative flow from ${from} to ${to}`} />}
          table={{ head: ["Day", ...cats.map((c) => c.name)], rows: list.map((d) => [d.day, ...cats.map((c) => val(d, c.id))]) }}
          csv={`cumulative-flow-${from}-${to}`}
          error={error}
        />
      </>
    );
  }
  const scopeLine = shown.map((d) => total(d));
  const doneLine = shown.map((d) => val(d, "done"));
  return (
    <>
      <Stats
        items={[
          { label: "Done", value: `${fmt(last ? val(last, "done") : 0)} ${unit}`, note: `of ${fmt(total(last))} in scope` },
          {
            label: "Scope added",
            value: `${total(last) - total(first) >= 0 ? "+" : ""}${fmt(total(last) - total(first))} ${unit}`,
            note: `since ${short(from)}`,
          },
        ]}
      />
      <Card
        title="Burn-up"
        read={`Total ${unit} in scope (dashed) against ${unit} done. The gap is the work left; a rising scope line is work added. The scope is the tasks as they are now (moved tasks count where they are today).`}
        legend={
          <Legend
            series={[
              { name: "Scope", colour: "var(--ink-2)", dash: true },
              { name: "Done", colour: "var(--c-done)" },
            ]}
          />
        }
        chart={
          <Lines
            series={[
              { name: "Scope", colour: "var(--ink-2)", values: scopeLine },
              { name: "Done", colour: "var(--c-done)", values: doneLine },
            ]}
            dashed={["Scope"]}
            labels={labels}
            unit={unit}
            label={`Burn-up from ${from} to ${to}`}
          />
        }
        table={{ head: ["Day", "Scope", "Done"], rows: list.map((d) => [d.day, total(d), val(d, "done")]) }}
        csv={`burnup-${from}-${to}`}
        error={error}
      />
    </>
  );
}

function CompletionReport({ kind, filter, from, to }: { kind: "cycle" | "throughput"; filter: Filter; from: string; to: string }) {
  const [data, error] = useReport(() => api.reportCompletions({ filter, from, to }), [JSON.stringify(filter), from, to]);
  const list = (data ?? []) as CompletionDto[];
  const [measure, setMeasure] = useState<"cycle" | "lead">("cycle");
  if (kind === "throughput") {
    // Weeks start on Monday.
    const monday = (ms: number) => {
      const d = new Date(ms);
      const s = Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate());
      return s - ((new Date(s).getUTCDay() + 6) % 7) * day;
    };
    const weeks: number[] = [];
    for (let w = monday(Date.parse(`${from}T00:00:00Z`)); w <= Date.parse(`${to}T00:00:00Z`); w += 7 * day) weeks.push(w);
    const count = weeks.map((w) => list.filter((c) => monday(Date.parse(c.done)) === w).length);
    const points = weeks.map((w) => list.filter((c) => monday(Date.parse(c.done)) === w).reduce((s, c) => s + c.estimate, 0));
    return (
      <>
        <Stats
          items={[
            { label: "Finished", value: tasks(list.length), note: `${fmt(points.reduce((a, b) => a + b, 0))} points` },
            { label: "Per week, median", value: tasks(quantile(count, 0.5)), note: `${fmt(quantile(points, 0.5))} points` },
          ]}
        />
        <Card
          title="Throughput"
          read="Tasks first done each week (weeks start on Monday). Steady bars make forecasts trustworthy; spikes usually mean work was closed in batches."
          chart={
            <Bars
              series={[{ name: "Tasks", colour: "var(--c-done)", values: count }]}
              labels={weeks.map((w) => short(iso(w)))}
              unit="tasks"
              label="Throughput per week"
            />
          }
          table={{ head: ["Week of", "Tasks", "Points"], rows: weeks.map((w, i) => [iso(w), count[i], points[i]]) }}
          csv={`throughput-${from}-${to}`}
          error={error}
        />
      </>
    );
  }
  const val = (c: CompletionDto) => (measure === "cycle" ? c.cycleDays : c.leadDays);
  const xs = list.map(val);
  const fromMs = Date.parse(`${from}T00:00:00Z`);
  const toMs = Date.parse(`${to}T00:00:00Z`) + day;
  const ticks: { at: number; text: string }[] = [];
  for (let i = 0; i <= 6; i++) {
    const at = fromMs + ((toMs - fromMs) * i) / 6;
    ticks.push({ at, text: short(iso(at)) });
  }
  return (
    <>
      <Stats
        items={[
          { label: "Median", value: `${fmt(quantile(xs, 0.5))} days`, note: measure === "cycle" ? "in progress to done" : "created to done" },
          { label: "85th percentile", value: `${fmt(quantile(xs, 0.85))} days`, note: "most tasks finish within this" },
          { label: "Finished", value: tasks(list.length), note: `${short(from)} to ${short(to)}` },
        ]}
      />
      <Card
        title={measure === "cycle" ? "Cycle time" : "Lead time"}
        read={
          measure === "cycle"
            ? "Each dot is a task, placed when it was first done, at the days from first leaving To do to done. Dots far above the 85% line are worth a look."
            : "Each dot is a task, placed when it was first done, at the days from being created to done: the wait a requester sees."
        }
        legend={
          <div className="seg" role="group" aria-label="Measure" style={{ margin: "12px 0 4px" }}>
            <button type="button" className={measure === "cycle" ? "on" : ""} onClick={() => setMeasure("cycle")}>
              Cycle time
            </button>
            <button type="button" className={measure === "lead" ? "on" : ""} onClick={() => setMeasure("lead")}>
              Lead time
            </button>
          </div>
        }
        chart={
          <Dots
            points={list.map((c) => ({ x: Date.parse(c.done), y: val(c), label: `${c.key} ${c.title}` }))}
            from={fromMs}
            to={toMs}
            refs={[
              { name: "50%", value: quantile(xs, 0.5) },
              { name: "85%", value: quantile(xs, 0.85) },
            ]}
            xLabels={ticks}
            unit="days"
            label={`${measure === "cycle" ? "Cycle" : "Lead"} time of ${list.length} tasks`}
          />
        }
        table={{
          head: ["Task", "Title", "Done", "Cycle days", "Lead days", "Estimate"],
          rows: list.map((c) => [c.key, c.title, c.done.slice(0, 10), c.cycleDays, c.leadDays, c.estimate]),
        }}
        csv={`${measure}-time-${from}-${to}`}
        error={error}
      />
    </>
  );
}

function AgingReport({ filter }: { filter: Filter }) {
  const [data, error] = useReport(() => api.reportAging({ filter }), [JSON.stringify(filter)]);
  const list = (data ?? []) as AgingDto[];
  const name = useNames(list.map((a) => a.assigneeId).filter(Boolean));
  const top = Math.max(1, ...list.map((a) => a.days));
  return (
    <>
      <Stats
        items={[
          { label: "In progress or blocked", value: tasks(list.length), note: `${list.filter((a) => a.category === "blocked").length} blocked` },
          { label: "Oldest", value: list[0] ? `${fmt(list[0].days)} days` : "—", note: list[0]?.key ?? "" },
          {
            label: "Median age",
            value: `${fmt(
              quantile(
                list.map((a) => a.days),
                0.5,
              ),
            )} days`,
            note: "since first leaving To do",
          },
        ]}
      />
      <Card
        title="Aging work in progress"
        read="Open work by how long since it first left To do, oldest first. Old items are the likeliest to be stuck: ask what they need."
        legend={
          <Legend
            series={[
              { name: "In progress", colour: "var(--c-prog)" },
              { name: "Blocked", colour: "var(--c-blocked)" },
            ]}
          />
        }
        chart={
          <div className="aging" role="list" aria-label="Aging work in progress">
            {list.length === 0 && <p className="muted">Nothing in progress.</p>}
            {list.slice(0, 40).map((a) => (
              <div key={a.taskId} className="aging-row" role="listitem">
                <a className="key" href={peekHref(a.key)}>
                  {a.key}
                </a>
                <span className="aging-title">{a.title}</span>
                <span className="muted aging-who">{a.assigneeId ? name(a.assigneeId) : "Unassigned"}</span>
                <span className="aging-bar">
                  <i style={{ width: `${(a.days / top) * 100}%`, background: a.category === "blocked" ? "var(--c-blocked)" : "var(--c-prog)" }} />
                </span>
                <b className="aging-days">{fmt(a.days)} d</b>
              </div>
            ))}
          </div>
        }
        table={{
          head: ["Task", "Title", "Category", "Assignee", "Since", "Days"],
          rows: list.map((a) => [
            a.key,
            a.title,
            a.category === "blocked" ? "Blocked" : "In progress",
            a.assigneeId ? name(a.assigneeId) : "",
            a.since.slice(0, 10),
            a.days,
          ]),
        }}
        csv="aging-work"
        error={error}
      />
    </>
  );
}

function PlannedReport({ filter }: { filter: Filter }) {
  const [data, error] = useReport(() => api.reportPlanned({ filter }), [JSON.stringify(filter)]);
  const list = (data ?? []) as PeriodResultDto[];
  const pts = list.some((r) => r.plannedPoints > 0);
  const v = (n: number, p: number) => (pts ? p : n);
  const unit = pts ? "pts" : "tasks";
  const lastR = list[list.length - 1];
  return (
    <>
      <Stats
        items={[
          {
            label: "Planned work delivered",
            value: lastR ? `${Math.round((v(lastR.plannedDone, lastR.plannedDonePoints) / Math.max(1, v(lastR.planned, lastR.plannedPoints))) * 100)}%` : "—",
            note: lastR ? lastR.name : "no period recorded yet",
          },
          {
            label: "Added after the start",
            value: lastR ? `${fmt(v(lastR.added, lastR.addedPoints))} ${unit}` : "—",
            note: lastR ? `${lastR.addedDone} done` : "",
          },
        ]}
      />
      <Card
        title="Planned vs. delivered"
        read="What targeted each period when it started (recorded at the start), how much of it was done at the end, and the work added after the start that got done. Running periods show where they stand now."
        legend={
          <Legend
            series={[
              { name: "Planned", colour: "var(--c-todo)" },
              { name: "Planned, done", colour: "var(--c-done)" },
              { name: "Added, done", colour: "var(--c-prog)" },
            ]}
          />
        }
        chart={
          list.length === 0 ? (
            <p className="muted">No period has started with a plan yet: the record is taken by the hourly job on a period's first day.</p>
          ) : (
            <Bars
              series={[
                { name: "Planned", colour: "var(--c-todo)", values: list.map((r) => v(r.planned, r.plannedPoints)) },
                { name: "Planned, done", colour: "var(--c-done)", values: list.map((r) => v(r.plannedDone, r.plannedDonePoints)) },
                { name: "Added, done", colour: "var(--c-prog)", values: list.map((r) => v(r.addedDone, r.addedDonePoints)) },
              ]}
              labels={list.map((r) => r.name)}
              unit={unit}
              label="Planned against delivered per period"
            />
          )
        }
        table={{
          head: ["Period", "Planned", "Planned done", "Planned points", "Planned done points", "Added", "Added done", "Dropped"],
          rows: list.map((r) => [r.name, r.planned, r.plannedDone, r.plannedPoints, r.plannedDonePoints, r.added, r.addedDone, r.dropped]),
        }}
        csv="planned-vs-delivered"
        error={error}
      />
    </>
  );
}

function WorklogReport({ project, from, to }: { project: string; from: string; to: string }) {
  const { projects } = useCatalog();
  const p = projects.find((x) => x.id === project);
  const [data, error] = useReport(() => (p ? api.projectWorklogs(p.id, from, to) : Promise.resolve([] as WorklogDto[])), [p?.id, from, to]);
  const list = (data ?? []) as WorklogDto[];
  const epicIds = [...new Set(list.map((e) => e.taskId).filter((x): x is string => !!x))];
  const [titles, setTitles] = useState<Map<string, string>>(new Map());
  useEffect(() => {
    if (epicIds.length === 0) return;
    api.query({ filter: leaf("id", ...epicIds), archived: true }).then(
      (ts) => setTitles(new Map(ts.map((t) => [t.id, `${t.key} ${t.title}`]))),
      () => undefined,
    );
  }, [epicIds.join(",")]);
  const name = useNames([...new Set(list.map((e) => e.userId))]);
  if (!p)
    return (
      <section className="chart-card">
        <div className="chart-head">
          <div>
            <h2>Worklogs</h2>
            <p>Pick a project above: a project's leads see everyone's time there.</p>
          </div>
        </div>
      </section>
    );
  const rows = new Map<string, Map<string, number>>();
  for (const e of list) {
    const epic = e.taskId ? (titles.get(e.taskId) ?? "…") : "No epic";
    const m = rows.get(epic) ?? new Map<string, number>();
    m.set(e.userId, (m.get(e.userId) ?? 0) + e.minutes);
    rows.set(epic, m);
  }
  const people = [...new Set(list.map((e) => e.userId))];
  const hours = (m: number) => Math.round((m / 60) * 100) / 100;
  const total = list.reduce((s, e) => s + e.minutes, 0);
  return (
    <>
      <Stats
        items={[
          { label: "Logged", value: `${fmt(hours(total))} h`, note: `${p.name}, ${short(from)} to ${short(to)}` },
          { label: "People", value: String(people.length), note: `${rows.size} epics or "no epic"` },
        ]}
      />
      <section className="chart-card">
        <div className="chart-head">
          <div>
            <h2>Worklogs</h2>
            <p>Hours per epic and person. Time is reported per epic; "No epic" is time on work outside any epic.</p>
          </div>
          <div className="actions" style={{ marginLeft: "auto" }}>
            <a className="btn" href={`${tenantPrefix()}/api/tracker/projects/${encodeURIComponent(p.id)}/worklogs.csv?from=${from}&to=${to}`} download>
              CSV, one row per entry
            </a>
          </div>
        </div>
        {error ? (
          <p role="alert" className="form-error">
            {error}
          </p>
        ) : (
          <div style={{ overflow: "auto", marginTop: 8 }}>
            <table className="tbl">
              <thead>
                <tr>
                  <th>Epic</th>
                  {people.map((u) => (
                    <th key={u} className="num">
                      {name(u)}
                    </th>
                  ))}
                  <th className="num">Total</th>
                </tr>
              </thead>
              <tbody>
                {[...rows].map(([epic, m]) => (
                  <tr key={epic}>
                    <td>{epic}</td>
                    {people.map((u) => (
                      <td key={u} className="num">
                        {m.get(u) ? fmt(hours(m.get(u)!)) : ""}
                      </td>
                    ))}
                    <td className="num">
                      <b>{fmt(hours([...m.values()].reduce((a, b) => a + b, 0)))}</b>
                    </td>
                  </tr>
                ))}
                {rows.size === 0 && (
                  <tr>
                    <td colSpan={people.length + 2} className="muted">
                      No time logged in this range.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </>
  );
}
