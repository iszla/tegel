import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { msg, t as now } from "@lingui/core/macro";
import { ChevronDown, ChevronLeft, ChevronRight } from "lucide-react";
import { and, api, leaf, type Period, type Task } from "./api";
import { Avatar, TypeIcon } from "./bits";
import { byId, useCatalog } from "./catalog";
import { useEvents, useFormat } from "../workspace";
import { peekHref } from "./nav";
import { useNames } from "./people";
import { usePeriods } from "./Planning";
import { useWords } from "./words";

const day = 86_400_000;
const utc = (d: string) => Date.parse(`${d}T00:00:00Z`);
const iso = (ms: number) => new Date(ms).toISOString().slice(0, 10);
const monthStart = (ms: number) => {
  const d = new Date(ms);
  return Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), 1);
};
const addMonths = (ms: number, n: number) => {
  const d = new Date(ms);
  return Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + n, 1);
};
const zooms = { month: 2, quarter: 6, year: 12 } as const;
type Zoom = keyof typeof zooms;
const zoomNames = { month: msg`Month`, quarter: msg`Quarter`, year: msg`Year` };
const ROW = 40;
const HEAD = 56;

type Row = { task: Task; depth: number; children: number };
type Span = { from: number; to: number; faint: boolean; label?: string };

// span is where a task's bar goes: start to due, filled in from its
// period when one end is missing; only a period gives a faint bar.
function span(it: Task, periods: Period[]): Span | null {
  const p = periods.find((x) => x.id === it.periodId);
  const from = it.start ? utc(it.start) : p ? utc(p.start) : it.due ? utc(it.due) - 14 * day : null;
  const to = it.due ? utc(it.due) + day : p ? utc(p.end) + day : it.start ? utc(it.start) + 14 * day : null;
  if (from === null || to === null) return null;
  return { from, to: Math.max(to, from + day), faint: !it.start && !it.due, label: !it.start && !it.due && p ? now`Target: ${p.name}` : undefined };
}

function progress(x: Task): number {
  const p = x.progress;
  if (p.points > 0) return p.donePoints / p.points;
  if (p.total > 0) return p.done / p.total;
  return x.category === "done" ? 1 : 0;
}

// Roadmap is a timeline of the top-most tasks of planning types, with
// their planning-type children. Bars run from start to due; drag a bar or
// its ends to move the dates.
export function Roadmap() {
  const { t } = useLingui();
  const f = useFormat();
  const { types, projects } = useCatalog();
  const typeOf = useMemo(() => byId(types), [types]);
  const periods = usePeriods();
  const [zoom, setZoom] = useState<Zoom>("quarter");
  const [project, setProject] = useState("");
  const [tasks, setTasks] = useState<Task[] | null>(null);
  const [blocks, setBlocks] = useState<[string, string][]>([]);
  const [closed, setClosed] = useState<Set<string>>(new Set());
  const [error, setError] = useState("");
  const today = Date.now();
  const current = periods.find((p) => utc(p.start) <= today && today < utc(p.end) + day);
  const [from, setFrom] = useState<number | null>(null);
  const start = from ?? monthStart(current ? utc(current.start) : today);
  const end = addMonths(start, zooms[zoom]);

  const planningIds = useMemo(() => types.filter((x) => x.planning).map((x) => x.id), [types]);
  const load = useCallback(async () => {
    if (planningIds.length === 0) return setTasks([]);
    try {
      const parts = [leaf("type", ...planningIds)];
      if (project) parts.push(leaf("project", project));
      const found = await api.query({ filter: and(...parts), limit: 2000 });
      found.sort((a, b) => (a.start || a.due || "9").localeCompare(b.start || b.due || "9") || a.key.localeCompare(b.key, undefined, { numeric: true }));
      setTasks(found);
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, [planningIds, project]);
  useEffect(() => void load(), [load]);
  useEvents(
    ["tasks"],
    () => void load(),
    () => void load(),
  );

  // Rows: roots are tasks whose parent isn't on the roadmap.
  const rows = useMemo(() => {
    const list = tasks ?? [];
    const ids = new Set(list.map((x) => x.id));
    const kids = new Map<string, Task[]>();
    for (const x of list) if (ids.has(x.parentId)) kids.set(x.parentId, [...(kids.get(x.parentId) ?? []), x]);
    const out: Row[] = [];
    const walk = (x: Task, depth: number) => {
      const c = kids.get(x.id) ?? [];
      out.push({ task: x, depth, children: c.length });
      if (!closed.has(x.id)) for (const k of c) walk(k, depth + 1);
    };
    for (const x of list) if (!ids.has(x.parentId)) walk(x, 0);
    return out;
  }, [tasks, closed]);

  // Links between the rows shown: "blocks" only.
  const rowKey = rows.map((r) => r.task.id).join(",");
  useEffect(() => {
    const ids = rowKey ? rowKey.split(",").slice(0, 80) : [];
    const shown = new Set(ids);
    let live = true;
    void Promise.all(ids.map((id) => api.links(id).catch(() => null))).then((all) => {
      if (!live) return;
      const pairs: [string, string][] = [];
      all.forEach((l, i) => {
        for (const x of l?.links ?? []) if (x.kind === "blocks" && shown.has(x.taskId)) pairs.push([ids[i], x.taskId]);
      });
      setBlocks(pairs);
    });
    return () => {
      live = false;
    };
  }, [rowKey]);

  const names = useNames((tasks ?? []).map((x) => x.assigneeId).filter(Boolean));
  const pct = (ms: number) => ((ms - start) / (end - start)) * 100;
  const months: number[] = [];
  for (let m = start; m < end; m = addMonths(m, 1)) months.push(m);
  const height = HEAD + rows.length * ROW;
  const spans = new Map(rows.map((r) => [r.task.id, span(r.task, periods)]));
  const rowOf = new Map(rows.map((r, i) => [r.task.id, i]));
  const shift = (n: number) => setFrom(addMonths(start, n));
  const range = `${f.month(iso(start))} – ${f.month(iso(end - day))}`;
  const planning = types
    .filter((x) => x.planning)
    .map((x) => x.name)
    .join(", ");

  return (
    <>
      <div className="page-head">
        <div>
          <h1>
            <Trans>Roadmap</Trans>
          </h1>
          <p className="sub">{[planning, range].filter(Boolean).join(" · ")}</p>
        </div>
        <div className="actions">
          <button type="button" className="btn btn-icon" aria-label={t`Earlier`} onClick={() => shift(-Math.max(1, zooms[zoom] / 2))}>
            <ChevronLeft className="ic" />
          </button>
          <button type="button" className="btn" onClick={() => setFrom(null)}>
            <Trans>Today</Trans>
          </button>
          <button type="button" className="btn btn-icon" aria-label={t`Later`} onClick={() => shift(Math.max(1, zooms[zoom] / 2))}>
            <ChevronRight className="ic" />
          </button>
          <div className="seg" role="group" aria-label={t`Zoom`}>
            {(Object.keys(zooms) as Zoom[]).map((z) => (
              <button key={z} type="button" className={zoom === z ? "on" : ""} aria-pressed={zoom === z} onClick={() => setZoom(z)}>
                {t(zoomNames[z])}
              </button>
            ))}
          </div>
          <select className="chip" aria-label={t`Project`} value={project} onChange={(e) => setProject(e.target.value)}>
            <option value="">
              <Trans>All projects</Trans>
            </option>
            {projects.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        </div>
      </div>
      <div className="legend" style={{ margin: "0 0 12px" }}>
        <span>
          <i style={{ background: "color-mix(in srgb, var(--t-ini) 30%, var(--surface))", border: "1px solid var(--t-ini)" }} />
          <Trans>Start to due date; the fill is progress</Trans>
        </span>
        <span>
          <i style={{ background: "repeating-linear-gradient(135deg, transparent 0 3px, var(--line-strong) 3px 4px)", border: "1px dashed var(--line-strong)" }} />
          <Trans>Only a target period</Trans>
        </span>
        <span>
          <i style={{ width: 2, height: 12, borderRadius: 1, background: "var(--accent)" }} />
          <Trans>Today</Trans>
        </span>
        <span>
          <i style={{ width: 14, height: 0, borderTop: "1.5px solid var(--icon)", borderRadius: 0 }} />
          <Trans>Blocks</Trans>
        </span>
        <span>
          <i style={{ width: 14, height: 0, borderTop: "1.5px dashed var(--blocked)", borderRadius: 0 }} />
          <Trans>Blocker ends after the blocked work starts</Trans>
        </span>
      </div>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      {tasks !== null && rows.length === 0 ? (
        <p className="muted">
          {planning ? (
            <Trans>Nothing to show yet. The roadmap has tasks of the types {planning}.</Trans>
          ) : (
            <Trans>The roadmap has tasks of planning types, and there are no such types.</Trans>
          )}
        </p>
      ) : (
        <div className="rm">
          <div className="rm-grid">
            <div className="rm-left">
              <div className="rm-head" style={{ padding: "0 12px 8px", fontSize: 12, fontWeight: 600, color: "var(--muted)" }}>
                <Trans>Task</Trans>
              </div>
              {rows.map((r) => (
                <div key={r.task.id} className="rm-row" style={{ paddingLeft: 12 + r.depth * 24 }}>
                  {r.children > 0 ? (
                    <button
                      type="button"
                      className="twist"
                      aria-label={closed.has(r.task.id) ? t`Expand` : t`Collapse`}
                      aria-expanded={!closed.has(r.task.id)}
                      onClick={() => setClosed((s) => (s.delete(r.task.id) ? new Set(s) : new Set(s).add(r.task.id)))}
                    >
                      {closed.has(r.task.id) ? <ChevronRight className="ic" /> : <ChevronDown className="ic" />}
                    </button>
                  ) : (
                    <span className="twist" />
                  )}
                  <TypeIcon type={typeOf.get(r.task.typeId)} />
                  <span className="key">{r.task.key}</span>
                  <a href={peekHref(r.task.key)} className="rm-title" style={{ fontWeight: r.depth === 0 ? 600 : 400 }}>
                    {r.task.title}
                  </a>
                  {closed.has(r.task.id) && (
                    <span className="muted" style={{ fontSize: 12 }}>
                      <Trans>{r.children} more</Trans>
                    </span>
                  )}
                  <span style={{ marginLeft: "auto" }}>{r.task.assigneeId && <Avatar id={r.task.assigneeId} name={names(r.task.assigneeId)} />}</span>
                </div>
              ))}
            </div>
            <Timeline
              height={height}
              start={start}
              end={end}
              months={months}
              periods={periods}
              rows={rows}
              spans={spans}
              rowOf={rowOf}
              blocks={blocks}
              pct={pct}
              zoom={zoom}
              onError={setError}
              onSaved={load}
            />
          </div>
        </div>
      )}
      <p className="muted" style={{ fontSize: 12, marginTop: 10 }}>
        <Trans>Drag a bar or its ends to change dates.</Trans>
      </p>
    </>
  );
}

function Timeline(props: {
  height: number;
  start: number;
  end: number;
  months: number[];
  periods: Period[];
  rows: Row[];
  spans: Map<string, Span | null>;
  rowOf: Map<string, number>;
  blocks: [string, string][];
  pct: (ms: number) => number;
  zoom: Zoom;
  onError: (e: string) => void;
  onSaved: () => void;
}) {
  const { t } = useLingui();
  const words = useWords();
  const monthName = new Intl.DateTimeFormat(useFormat().locale, { month: props.zoom === "year" ? "short" : "long", timeZone: "UTC" });
  const { height, start, end, months, periods, rows, spans, rowOf, blocks, pct } = props;
  const box = useRef<HTMLDivElement>(null);
  const [drag, setDrag] = useState<{ id: string; mode: "move" | "start" | "end"; x: number; dx: number } | null>(null);
  const days = (dx: number) => {
    const w = box.current?.getBoundingClientRect().width ?? 1;
    return Math.round((dx / w) * ((end - start) / day));
  };
  const moved = (id: string): Span | null => {
    const s = spans.get(id);
    if (!s || !drag || drag.id !== id) return s ?? null;
    const d = days(drag.dx) * day;
    if (drag.mode === "move") return { ...s, from: s.from + d, to: s.to + d };
    if (drag.mode === "start") return { ...s, from: Math.min(s.from + d, s.to - day) };
    return { ...s, to: Math.max(s.to + d, s.from + day) };
  };
  const finish = async () => {
    if (!drag) return;
    const d = days(drag.dx);
    const s = spans.get(drag.id);
    setDrag(null);
    if (!s || d === 0) return;
    const m = { ...s };
    if (drag.mode !== "end") m.from += d * day;
    if (drag.mode !== "start") m.to += d * day;
    try {
      await api.update(drag.id, { start: iso(m.from), due: iso(m.to - day) });
      props.onSaved();
    } catch (e) {
      props.onError((e as Error).message);
    }
  };
  const today = Date.now();
  const y = (i: number) => HEAD + i * ROW + ROW / 2;

  return (
    <div
      ref={box}
      className="rm-time"
      style={{ height }}
      onPointerMove={(e) => drag && setDrag({ ...drag, dx: e.clientX - drag.x })}
      onPointerUp={() => void finish()}
      onPointerLeave={() => drag && void finish()}
    >
      {periods
        .filter((p) => utc(p.end) + day > start && utc(p.start) < end)
        .map((p, i) => {
          const l = Math.max(0, pct(utc(p.start)));
          const r = Math.min(100, pct(utc(p.end) + day));
          return (
            <div key={p.id} className="rm-period" style={{ left: `${l}%`, width: `${r - l}%`, background: i % 2 === 0 ? "var(--bg)" : undefined }}>
              <b title={p.name}>{p.name}</b>
            </div>
          );
        })}
      <div className="rm-months" style={{ display: "block" }}>
        {months.map((m, i) => {
          const next = addMonths(m, 1);
          const label = monthName.format(m);
          return (
            <span key={m} style={{ position: "absolute", top: 0, bottom: 0, left: `${pct(m)}%`, width: `${pct(next) - pct(m)}%`, borderLeft: i === 0 ? 0 : undefined }}>
              {label}
            </span>
          );
        })}
      </div>
      <div
        style={{
          position: "absolute",
          inset: `${HEAD}px 0 0 0`,
          background: `repeating-linear-gradient(to bottom, transparent 0 ${ROW - 1}px, var(--line) ${ROW - 1}px ${ROW}px)`,
        }}
        aria-hidden="true"
      />
      {rows.map((r, i) => {
        const s = moved(r.task.id);
        if (!s || s.to <= start || s.from >= end) return null;
        const l = pct(s.from);
        const w = pct(s.to) - l;
        const done = Math.round(progress(r.task) * 100);
        const ini = r.depth === 0 && r.children > 0;
        return (
          <div
            key={r.task.id}
            className={`rm-bar${ini ? " ini" : ""}${s.faint ? " faint" : ""}${drag?.id === r.task.id ? " dragging" : ""}`}
            style={{ top: y(i) - 11, left: `${l}%`, width: `${w}%` }}
            title={`${r.task.key} ${r.task.title}: ${words.range(iso(s.from), iso(s.to - day))}`}
            onPointerDown={(e) => {
              const rect = e.currentTarget.getBoundingClientRect();
              const mode = e.clientX - rect.left < 8 ? "start" : rect.right - e.clientX < 8 ? "end" : "move";
              e.currentTarget.setPointerCapture?.(e.pointerId);
              setDrag({ id: r.task.id, mode, x: e.clientX, dx: 0 });
            }}
          >
            {!s.faint && <i style={{ width: `${done}%` }} />}
            <span style={l < 0 ? { paddingLeft: `calc(${(-l / w) * 100}% + 8px)` } : undefined}>{s.label ?? words.percent(done / 100)}</span>
          </div>
        );
      })}
      {today >= start && today < end && <div className="rm-today" style={{ left: `${pct(today)}%` }} title={t`Today`} />}
      <svg className="rm-deps" width="100%" height={height} aria-hidden="true">
        {blocks.map(([a, b]) => {
          const sa = moved(a);
          const sb = moved(b);
          const ia = rowOf.get(a);
          const ib = rowOf.get(b);
          if (!sa || !sb || ia === undefined || ib === undefined) return null;
          const late = sa.to > sb.from;
          const colour = late ? "var(--blocked)" : "var(--icon)";
          return (
            <g key={a + b} stroke={colour} strokeWidth={1.5} strokeDasharray={late ? "4 3" : undefined} fill="none">
              <line x1={`${pct(sa.to)}%`} y1={y(ia)} x2={`${pct(sb.from)}%`} y2={y(ib)} />
              <circle cx={`${pct(sb.from)}%`} cy={y(ib)} r={3} fill={colour} />
            </g>
          );
        })}
      </svg>
      <div className="sr-only">
        {blocks.map(([a, b]) => {
          const ra = rows[rowOf.get(a) ?? -1]?.task;
          const rb = rows[rowOf.get(b) ?? -1]?.task;
          return ra && rb ? <span key={a + b}>{t`${ra.key} blocks ${rb.key}. `}</span> : null;
        })}
      </div>
    </div>
  );
}
