import { useEffect, useMemo, useState, type ReactNode } from "react";
import { msg, plural } from "@lingui/core/macro";
import { Trans, useLingui } from "@lingui/react/macro";
import { and, api, leaf, type Filter } from "./api";
import { Bars, Dots, Legend, Lines, StackedArea, type Series } from "./Charts";
import { useCatalog } from "./catalog";
import { go, href, peekHref } from "./nav";
import { tenantPrefix } from "../workspace";
import { useNames } from "./people";
import { usePeriods } from "./Planning";
import { useWords } from "./words";
import type { AgingDto, CompletionDto, FlowDayDto, PeriodResultDto, WorklogDto } from "../client";

const reportKinds = [
  { id: "flow", group: msg`Flow`, name: msg`Cumulative flow` },
  { id: "cycle", group: msg`Flow`, name: msg`Cycle and lead time` },
  { id: "aging", group: msg`Flow`, name: msg`Aging work in progress` },
  { id: "burnup", group: msg`Delivery`, name: msg`Burn-up` },
  { id: "throughput", group: msg`Delivery`, name: msg`Throughput` },
  { id: "planned", group: msg`Delivery`, name: msg`Planned and delivered` },
  { id: "worklogs", group: msg`Time`, name: msg`Logged time` },
] as const;
type Kind = (typeof reportKinds)[number]["id"];

function useCategories() {
  const { t } = useLingui();
  return [
    { id: "done", name: t({ message: "Done", context: "an amount of work" }), colour: "var(--c-done)" },
    { id: "blocked", name: t`Blocked`, colour: "var(--c-blocked)" },
    { id: "in_progress", name: t`In progress`, colour: "var(--c-prog)" },
    { id: "todo", name: t`To do`, colour: "var(--c-todo)" },
  ];
}
const day = 86_400_000;
const iso = (ms: number) => new Date(ms).toISOString().slice(0, 10);
const quantile = (xs: number[], q: number) => {
  if (xs.length === 0) return 0;
  const s = [...xs].sort((a, b) => a - b);
  return s[Math.min(s.length - 1, Math.floor(q * (s.length - 1) + 0.5))];
};

type Scope = { project: string; dates: string; workOnly: boolean };

// Reports: a report list on the left and a shared scope (project, dates,
// work items or everything). Every report has a line on how to read it,
// a table view and CSV.
export function Reports({ params }: { params: Record<string, string> }) {
  const { t } = useLingui();
  const words = useWords();
  const kind = params.kind ?? "flow";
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
    const planning = types.filter((x) => x.planning).map((x) => x.id);
    if (scope.workOnly && planning.length) parts.push({ op: "not", children: [leaf("type", ...planning)] });
    return parts.length === 0 ? {} : parts.length === 1 ? parts[0] : and(...parts);
  }, [scope, types]);
  const k = (reportKinds.find((r) => r.id === kind)?.id ?? "flow") as Kind;
  const p = projects.find((x) => x.id === scope.project);

  return (
    <>
      <div className="page-head">
        <div>
          <h1>
            <Trans>Task reports</Trans>
          </h1>
          <p className="sub">
            {[p ? p.name : t`All projects you can see`, scope.workOnly && t`without planning types such as epics`, words.range(from, to)].filter(Boolean).join(" · ")}
          </p>
        </div>
        <div className="actions rep-scope">
          <select className="chip" aria-label={t`Project`} value={scope.project} onChange={(e) => setScope({ ...scope, project: e.target.value })}>
            <option value="">
              <Trans>All projects</Trans>
            </option>
            {projects.map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
          </select>
          <select className="chip" aria-label={t`Dates`} value={scope.dates} onChange={(e) => setScope({ ...scope, dates: e.target.value })}>
            <option value="30">
              <Trans>Last 30 days</Trans>
            </option>
            <option value="90">
              <Trans>Last 90 days</Trans>
            </option>
            <option value="365">
              <Trans context="365 days">Last year</Trans>
            </option>
            {periods.map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
          </select>
          <label className="check">
            <input type="checkbox" checked={scope.workOnly} onChange={(e) => setScope({ ...scope, workOnly: e.target.checked })} /> <Trans>Without planning types</Trans>
          </label>
        </div>
      </div>
      <div className="rep">
        <nav className="rep-nav" aria-label={t`Reports`}>
          {reportKinds.map((r, i) => (
            <span key={r.id} style={{ display: "contents" }}>
              {(i === 0 || reportKinds[i - 1].group.id !== r.group.id) && <div className="label">{t(r.group)}</div>}
              <a
                href={href({ name: "reports", kind: r.id })}
                className={k === r.id ? "on" : undefined}
                aria-current={k === r.id ? "page" : undefined}
                onClick={(e) => (e.preventDefault(), go(href({ name: "reports", kind: r.id })))}
              >
                {t(r.name)}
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
function Card(props: { title: string; read: string; chart: ReactNode; table: { head: string[]; rows: (string | number)[][] }; csv: string; legend?: ReactNode; error?: string }) {
  const { t } = useLingui();
  const { num } = useWords();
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
          <div className="seg" role="group" aria-label={t`View`}>
            <button type="button" className={view === "chart" ? "on" : ""} aria-pressed={view === "chart"} onClick={() => setView("chart")}>
              <Trans>Chart</Trans>
            </button>
            <button type="button" className={view === "table" ? "on" : ""} aria-pressed={view === "table"} onClick={() => setView("table")}>
              <Trans>Table</Trans>
            </button>
          </div>
          <button type="button" className="btn" onClick={download} disabled={props.table.rows.length === 0}>
            <Trans>CSV</Trans>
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
                      {typeof c === "number" ? num(c) : c}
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
  const { t } = useLingui();
  const words = useWords();
  const cats = useCategories();
  const [days, error] = useReport(() => api.reportFlow({ filter, from, to }), [JSON.stringify(filter), from, to]);
  const list = (days ?? []) as FlowDayDto[];
  const usePoints = list.some((d) => Object.values(d.points ?? {}).some((v) => v > 0));
  const unit = usePoints ? words.points : words.tasks;
  const val = (d: FlowDayDto, c: string) => (usePoints ? (d.points?.[c] ?? 0) : (d.count?.[c] ?? 0));
  // Long ranges show one point a week (the last day of each).
  const shown = list.length > 45 ? list.filter((_, i) => (list.length - 1 - i) % 7 === 0) : list;
  const labels = shown.map((d) => words.day(d.day));
  const first = list[0];
  const last = list[list.length - 1];
  const total = (d?: FlowDayDto) => (d ? cats.reduce((s, c) => s + val(d, c.id), 0) : 0);
  const wip = (d?: FlowDayDto) => (d ? val(d, "in_progress") + val(d, "blocked") : 0);

  if (kind === "flow") {
    const peak = words.num(Math.max(0, ...list.map(wip)));
    const series: Series[] = cats.map((c) => ({ name: c.name, colour: c.colour, values: shown.map((d) => val(d, c.id)) }));
    return (
      <>
        <Stats
          items={[
            {
              label: t`Done in the range`,
              value: unit(val(last ?? ({} as FlowDayDto), "done") - val(first ?? ({} as FlowDayDto), "done")),
              note: words.range(from, to),
            },
            { label: t`Work in progress, now`, value: unit(wip(last)), note: t`${peak} at most` },
            { label: t`Blocked, now`, value: unit(last ? val(last, "blocked") : 0), note: t`in a blocked status` },
          ]}
        />
        <Card
          title={t`Cumulative flow`}
          read={t`How much is in each kind of status over time. An “In progress” band that widens means that work is piling up; a flat “Done” band means that nothing is finished.`}
          legend={<Legend series={[...cats].reverse()} />}
          chart={<StackedArea series={series} labels={labels} unit={unit} label={t`Cumulative flow`} />}
          table={{ head: [t`Day`, ...cats.map((c) => c.name)], rows: list.map((d) => [d.day, ...cats.map((c) => val(d, c.id))]) }}
          csv={`cumulative-flow-${from}-${to}`}
          error={error}
        />
      </>
    );
  }
  const all = words.num(total(last));
  const since = words.day(from);
  const scopeLine = shown.map((d) => total(d));
  const doneLine = shown.map((d) => val(d, "done"));
  return (
    <>
      <Stats
        items={[
          { label: t({ message: "Done", context: "an amount of work" }), value: unit(last ? val(last, "done") : 0), note: t`of ${all} in all` },
          {
            label: t`Scope added`,
            value: `${total(last) - total(first) > 0 ? "+" : ""}${unit(total(last) - total(first))}`,
            note: t`since ${since}`,
          },
        ]}
      />
      <Card
        title={t`Burn-up`}
        read={t`Everything there is to do (dashed) against what is done. The gap is what is left; a dashed line that rises is work that was added. Tasks that moved count where they are today.`}
        legend={
          <Legend
            series={[
              { name: t`Scope`, colour: "var(--ink-2)", dash: true },
              { name: t({ message: "Done", context: "an amount of work" }), colour: "var(--c-done)" },
            ]}
          />
        }
        chart={
          <Lines
            series={[
              { name: t`Scope`, colour: "var(--ink-2)", values: scopeLine },
              { name: t({ message: "Done", context: "an amount of work" }), colour: "var(--c-done)", values: doneLine },
            ]}
            dashed={[t`Scope`]}
            labels={labels}
            unit={unit}
            label={t`Burn-up`}
          />
        }
        table={{ head: [t`Day`, t`Scope`, t({ message: "Done", context: "an amount of work" })], rows: list.map((d) => [d.day, total(d), val(d, "done")]) }}
        csv={`burnup-${from}-${to}`}
        error={error}
      />
    </>
  );
}

function CompletionReport({ kind, filter, from, to }: { kind: "cycle" | "throughput"; filter: Filter; from: string; to: string }) {
  const { t } = useLingui();
  const words = useWords();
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
            { label: t({ message: "Finished", context: "several tasks" }), value: words.tasks(list.length), note: words.points(points.reduce((a, b) => a + b, 0)) },
            { label: t`In a usual week`, value: words.tasks(quantile(count, 0.5)), note: words.points(quantile(points, 0.5)) },
          ]}
        />
        <Card
          title={t`Throughput`}
          read={t`Tasks finished for the first time each week. Even bars make it possible to tell when something will be done; high ones usually mean that many were closed at once.`}
          chart={
            <Bars
              series={[{ name: t`Tasks`, colour: "var(--c-done)", values: count }]}
              labels={weeks.map((w) => words.day(iso(w)))}
              unit={words.tasks}
              label={t`Throughput per week`}
            />
          }
          table={{ head: [t`Week from`, t`Tasks`, t`Points`], rows: weeks.map((w, i) => [iso(w), count[i], points[i]]) }}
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
    ticks.push({ at, text: words.day(iso(at)) });
  }
  return (
    <>
      <Stats
        items={[
          { label: t`Half are done within`, value: words.days(quantile(xs, 0.5)), note: measure === "cycle" ? t`from started to done` : t`from created to done` },
          { label: t`Most are done within`, value: words.days(quantile(xs, 0.85)), note: t`85% of the tasks` },
          { label: t({ message: "Finished", context: "several tasks" }), value: words.tasks(list.length), note: words.range(from, to) },
        ]}
      />
      <Card
        title={measure === "cycle" ? t`Cycle time` : t`Lead time`}
        read={
          measure === "cycle"
            ? t`Each dot is a task, on the day it was first done. The higher up, the more days since work on it started. Dots far above the 85% line are worth a look.`
            : t`Each dot is a task, on the day it was first done. The higher up, the more days since it was created: how long somebody waited for it.`
        }
        legend={
          <div className="seg" role="group" aria-label={t`Measure`} style={{ margin: "12px 0 4px" }}>
            <button type="button" className={measure === "cycle" ? "on" : ""} onClick={() => setMeasure("cycle")}>
              <Trans>Cycle time</Trans>
            </button>
            <button type="button" className={measure === "lead" ? "on" : ""} onClick={() => setMeasure("lead")}>
              <Trans>Lead time</Trans>
            </button>
          </div>
        }
        chart={
          <Dots
            points={list.map((c) => ({ x: Date.parse(c.done), y: val(c), label: `${c.key} ${c.title}` }))}
            from={fromMs}
            to={toMs}
            refs={[
              { name: words.percent(0.5), value: quantile(xs, 0.5) },
              { name: words.percent(0.85), value: quantile(xs, 0.85) },
            ]}
            xLabels={ticks}
            unit={words.days}
            label={measure === "cycle" ? t`Cycle time` : t`Lead time`}
          />
        }
        table={{
          head: [t`Task`, t`Title`, t`Done`, t`Days from started`, t`Days from created`, t`Estimate`],
          rows: list.map((c) => [c.key, c.title, c.done.slice(0, 10), c.cycleDays, c.leadDays, c.estimate]),
        }}
        csv={`${measure}-time-${from}-${to}`}
        error={error}
      />
    </>
  );
}

function AgingReport({ filter }: { filter: Filter }) {
  const { t } = useLingui();
  const words = useWords();
  const [data, error] = useReport(() => api.reportAging({ filter }), [JSON.stringify(filter)]);
  const list = (data ?? []) as AgingDto[];
  const name = useNames(list.map((a) => a.assigneeId).filter(Boolean));
  const top = Math.max(1, ...list.map((a) => a.days));
  const blocked = list.filter((a) => a.category === "blocked").length;
  return (
    <>
      <Stats
        items={[
          { label: t`In progress or blocked`, value: words.tasks(list.length), note: t`${blocked} blocked` },
          { label: t`Oldest`, value: list[0] ? words.days(list[0].days) : "–", note: list[0]?.key ?? "" },
          {
            label: t`Median age`,
            value: words.days(
              quantile(
                list.map((a) => a.days),
                0.5,
              ),
            ),
            note: t`since work on it started`,
          },
        ]}
      />
      <Card
        title={t`Aging work in progress`}
        read={t`Open work by how long ago it was started, the oldest first. Old work is often stuck: ask what it needs.`}
        legend={
          <Legend
            series={[
              { name: t`In progress`, colour: "var(--c-prog)" },
              { name: t`Blocked`, colour: "var(--c-blocked)" },
            ]}
          />
        }
        chart={
          <div className="aging" role="list" aria-label={t`Aging work in progress`}>
            {list.length === 0 && (
              <p className="muted">
                <Trans>Nothing in progress.</Trans>
              </p>
            )}
            {list.slice(0, 40).map((a) => (
              <div key={a.taskId} className="aging-row" role="listitem">
                <a className="key" href={peekHref(a.key)}>
                  {a.key}
                </a>
                <span className="aging-title">{a.title}</span>
                <span className="muted aging-who">{a.assigneeId ? name(a.assigneeId) : t`Unassigned`}</span>
                <span className="aging-bar">
                  <i style={{ width: `${(a.days / top) * 100}%`, background: a.category === "blocked" ? "var(--c-blocked)" : "var(--c-prog)" }} />
                </span>
                <b className="aging-days">{words.days(a.days)}</b>
              </div>
            ))}
          </div>
        }
        table={{
          head: [t`Task`, t`Title`, t`Status`, t`Assignee`, t`Since`, t`Days`],
          rows: list.map((a) => [a.key, a.title, a.category === "blocked" ? t`Blocked` : t`In progress`, a.assigneeId ? name(a.assigneeId) : "", a.since.slice(0, 10), a.days]),
        }}
        csv="aging-work"
        error={error}
      />
    </>
  );
}

function PlannedReport({ filter }: { filter: Filter }) {
  const { t } = useLingui();
  const words = useWords();
  const [data, error] = useReport(() => api.reportPlanned({ filter }), [JSON.stringify(filter)]);
  const list = (data ?? []) as PeriodResultDto[];
  const pts = list.some((r) => r.plannedPoints > 0);
  const v = (n: number, p: number) => (pts ? p : n);
  const unit = pts ? words.points : words.tasks;
  const lastR = list[list.length - 1];
  return (
    <>
      <Stats
        items={[
          {
            label: t`Planned work delivered`,
            value: lastR ? words.percent((v(lastR.plannedDone, lastR.plannedDonePoints) / Math.max(1, v(lastR.planned, lastR.plannedPoints)))) : "–",
            note: lastR ? lastR.name : t`no period recorded yet`,
          },
          {
            label: t`Added after the start`,
            value: lastR ? unit(v(lastR.added, lastR.addedPoints)) : "–",
            note: lastR ? t`${lastR.addedDone} of them done` : "",
          },
        ]}
      />
      <Card
        title={t`Planned and delivered`}
        read={t`What was planned when each period started, how much of it was done when it ended, and what was added later and got done. A period under way shows how it stands now.`}
        legend={
          <Legend
            series={[
              { name: t`Planned`, colour: "var(--c-todo)" },
              { name: t`Planned, done`, colour: "var(--c-done)" },
              { name: t`Added, done`, colour: "var(--c-prog)" },
            ]}
          />
        }
        chart={
          list.length === 0 ? (
            <p className="muted">
              <Trans>No period has started with a plan yet. The plan is recorded on a period's first day.</Trans>
            </p>
          ) : (
            <Bars
              series={[
                { name: t`Planned`, colour: "var(--c-todo)", values: list.map((r) => v(r.planned, r.plannedPoints)) },
                { name: t`Planned, done`, colour: "var(--c-done)", values: list.map((r) => v(r.plannedDone, r.plannedDonePoints)) },
                { name: t`Added, done`, colour: "var(--c-prog)", values: list.map((r) => v(r.addedDone, r.addedDonePoints)) },
              ]}
              labels={list.map((r) => r.name)}
              unit={unit}
              label={t`Planned against delivered per period`}
            />
          )
        }
        table={{
          head: [t`Period`, t`Planned`, t`Planned, done`, t`Planned points`, t`Planned points, done`, t({ message: "Added", context: "after the start" }), t`Added, done`, t`Taken out`],
          rows: list.map((r) => [r.name, r.planned, r.plannedDone, r.plannedPoints, r.plannedDonePoints, r.added, r.addedDone, r.dropped]),
        }}
        csv="planned-vs-delivered"
        error={error}
      />
    </>
  );
}

function WorklogReport({ project, from, to }: { project: string; from: string; to: string }) {
  const { t } = useLingui();
  const words = useWords();
  const { projects } = useCatalog();
  const p = projects.find((x) => x.id === project);
  const [data, error] = useReport(() => (p ? api.projectWorklogs(p.id, from, to) : Promise.resolve([] as WorklogDto[])), [p?.id, from, to]);
  const list = (data ?? []) as WorklogDto[];
  const epicIds = [...new Set(list.map((e) => e.taskId).filter((x): x is string => !!x))];
  const [titles, setTitles] = useState<Map<string, string>>(new Map());
  useEffect(() => {
    if (epicIds.length === 0) return;
    api.query({ filter: leaf("id", ...epicIds), archived: true }).then(
      (ts) => setTitles(new Map(ts.map((x) => [x.id, `${x.key} ${x.title}`]))),
      () => undefined,
    );
  }, [epicIds.join(",")]);
  const name = useNames([...new Set(list.map((e) => e.userId))]);
  if (!p)
    return (
      <section className="chart-card">
        <div className="chart-head">
          <div>
            <h2>
              <Trans>Logged time</Trans>
            </h2>
            <p>
              <Trans>Pick a project above: a project's leads see everyone's time there.</Trans>
            </p>
          </div>
        </div>
      </section>
    );
  const rows = new Map<string, Map<string, number>>();
  for (const e of list) {
    const epic = e.taskId ? (titles.get(e.taskId) ?? "…") : t`No epic`;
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
          { label: t`Logged`, value: `${words.num(hours(total))} h`, note: `${p.name}, ${words.range(from, to)}` },
          { label: t`People`, value: String(people.length), note: t`${plural(rows.size, { one: "on # epic", other: "on # epics" })}` },
        ]}
      />
      <section className="chart-card">
        <div className="chart-head">
          <div>
            <h2>
              <Trans>Logged time</Trans>
            </h2>
            <p>
              <Trans>Hours per epic and person. “No epic” is time on work outside any epic.</Trans>
            </p>
          </div>
          <div className="actions" style={{ marginLeft: "auto" }}>
            <a className="btn" href={`${tenantPrefix()}/api/tracker/projects/${encodeURIComponent(p.id)}/worklogs.csv?from=${from}&to=${to}`} download>
              <Trans>CSV, one row per entry</Trans>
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
                  <th>
                    <Trans>Epic</Trans>
                  </th>
                  {people.map((u) => (
                    <th key={u} className="num">
                      {name(u)}
                    </th>
                  ))}
                  <th className="num">
                    <Trans>Total</Trans>
                  </th>
                </tr>
              </thead>
              <tbody>
                {[...rows].map(([epic, m]) => (
                  <tr key={epic}>
                    <td>{epic}</td>
                    {people.map((u) => (
                      <td key={u} className="num">
                        {m.get(u) ? words.num(hours(m.get(u)!)) : ""}
                      </td>
                    ))}
                    <td className="num">
                      <b>{words.num(hours([...m.values()].reduce((a, b) => a + b, 0)))}</b>
                    </td>
                  </tr>
                ))}
                {rows.size === 0 && (
                  <tr>
                    <td colSpan={people.length + 2} className="muted">
                      <Trans>No time logged in this range.</Trans>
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
