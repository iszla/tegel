import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ChevronDown, ChevronLeft, ChevronRight } from "lucide-react";
import { and, api, leaf, type Period, type Task } from "./api";
import { Avatar, TypeIcon } from "./bits";
import { byId, useCatalog } from "./catalog";
import { useLive } from "./live";
import { peekHref } from "./nav";
import { useNames } from "./people";
import { usePeriods } from "./Planning";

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
const ROW = 40;
const HEAD = 56;

type Row = { task: Task; depth: number; children: number };
type Span = { from: number; to: number; faint: boolean; label?: string };

// span is where a task's bar goes: start to due, filled in from its
// period when one end is missing; only a period gives a faint bar.
function span(t: Task, periods: Period[]): Span | null {
  const p = periods.find((x) => x.id === t.periodId);
  const from = t.start ? utc(t.start) : p ? utc(p.start) : t.due ? utc(t.due) - 14 * day : null;
  const to = t.due ? utc(t.due) + day : p ? utc(p.end) + day : t.start ? utc(t.start) + 14 * day : null;
  if (from === null || to === null) return null;
  return { from, to: Math.max(to, from + day), faint: !t.start && !t.due, label: !t.start && !t.due && p ? `Target: ${p.name}` : undefined };
}

function progress(t: Task): number {
  const p = t.progress;
  if (p.points > 0) return p.donePoints / p.points;
  if (p.total > 0) return p.done / p.total;
  return t.category === "done" ? 1 : 0;
}

// Roadmap is a timeline of the top-most tasks of planning types, with
// their planning-type children. Bars run from start to due; drag a bar or
// its ends to move the dates.
export function Roadmap() {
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

  const planning = useMemo(() => types.filter((t) => t.planning).map((t) => t.id), [types]);
  const load = useCallback(async () => {
    if (planning.length === 0) return setTasks([]);
    try {
      const parts = [leaf("type", ...planning)];
      if (project) parts.push(leaf("project", project));
      const found = await api.query({ filter: and(...parts), limit: 2000 });
      found.sort((a, b) => (a.start || a.due || "9").localeCompare(b.start || b.due || "9") || a.key.localeCompare(b.key, undefined, { numeric: true }));
      setTasks(found);
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, [planning, project]);
  useEffect(() => void load(), [load]);
  useLive(
    ["tasks"],
    () => void load(),
    () => void load(),
  );

  // Rows: roots are tasks whose parent isn't on the roadmap.
  const rows = useMemo(() => {
    const list = tasks ?? [];
    const ids = new Set(list.map((t) => t.id));
    const kids = new Map<string, Task[]>();
    for (const t of list) if (ids.has(t.parentId)) kids.set(t.parentId, [...(kids.get(t.parentId) ?? []), t]);
    const out: Row[] = [];
    const walk = (t: Task, depth: number) => {
      const c = kids.get(t.id) ?? [];
      out.push({ task: t, depth, children: c.length });
      if (!closed.has(t.id)) for (const k of c) walk(k, depth + 1);
    };
    for (const t of list) if (!ids.has(t.parentId)) walk(t, 0);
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

  const names = useNames((tasks ?? []).map((t) => t.assigneeId).filter(Boolean));
  const pct = (ms: number) => ((ms - start) / (end - start)) * 100;
  const months: number[] = [];
  for (let m = start; m < end; m = addMonths(m, 1)) months.push(m);
  const height = HEAD + rows.length * ROW;
  const spans = new Map(rows.map((r) => [r.task.id, span(r.task, periods)]));
  const rowOf = new Map(rows.map((r, i) => [r.task.id, i]));
  const shift = (n: number) => setFrom(addMonths(start, n));
  const range = `${new Date(start).toLocaleDateString(undefined, { month: "long", year: "numeric", timeZone: "UTC" })} to ${new Date(end - day).toLocaleDateString(undefined, { month: "long", year: "numeric", timeZone: "UTC" })}`;

  return (
    <>
      <div className="page-head">
        <div>
          <h1>Roadmap</h1>
          <p className="sub">
            {types
              .filter((t) => t.planning)
              .map((t) => t.name)
              .join(" and ") || "Planning types"}
            , {range}
          </p>
        </div>
        <div className="actions">
          <button type="button" className="btn btn-icon" aria-label="Earlier" onClick={() => shift(-Math.max(1, zooms[zoom] / 2))}>
            <ChevronLeft className="ic" />
          </button>
          <button type="button" className="btn" onClick={() => setFrom(null)}>
            Today
          </button>
          <button type="button" className="btn btn-icon" aria-label="Later" onClick={() => shift(Math.max(1, zooms[zoom] / 2))}>
            <ChevronRight className="ic" />
          </button>
          <div className="seg" role="group" aria-label="Zoom">
            {(Object.keys(zooms) as Zoom[]).map((z) => (
              <button key={z} type="button" className={zoom === z ? "on" : ""} aria-pressed={zoom === z} onClick={() => setZoom(z)}>
                {z[0].toUpperCase() + z.slice(1)}
              </button>
            ))}
          </div>
          <select className="chip" aria-label="Project" value={project} onChange={(e) => setProject(e.target.value)}>
            <option value="">All projects</option>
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
          Start to due date; the fill is progress
        </span>
        <span>
          <i
            style={{ background: "repeating-linear-gradient(135deg, transparent 0 3px, var(--line-strong) 3px 4px)", border: "1px dashed var(--line-strong)" }}
          />
          Only a target period
        </span>
        <span>
          <i style={{ width: 2, height: 12, borderRadius: 1, background: "var(--accent)" }} />
          Today
        </span>
        <span>
          <i style={{ width: 14, height: 0, borderTop: "1.5px solid var(--icon)", borderRadius: 0 }} />
          Blocks
        </span>
        <span>
          <i style={{ width: 14, height: 0, borderTop: "1.5px dashed var(--blocked)", borderRadius: 0 }} />
          Blocker ends after the blocked work starts
        </span>
      </div>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      {tasks !== null && rows.length === 0 ? (
        <p className="muted">
          No{" "}
          {types
            .filter((t) => t.planning)
            .map((t) => t.name.toLowerCase())
            .join(" or ") || "tasks of a planning type"}{" "}
          yet. Mark a type as a planning type in admin to put its tasks on the roadmap.
        </p>
      ) : (
        <div className="rm">
          <div className="rm-grid">
            <div className="rm-left">
              <div className="rm-head" style={{ padding: "0 12px 8px", fontSize: 12, fontWeight: 600, color: "var(--muted)" }}>
                Task
              </div>
              {rows.map((r) => (
                <div key={r.task.id} className="rm-row" style={{ paddingLeft: 12 + r.depth * 24 }}>
                  {r.children > 0 ? (
                    <button
                      type="button"
                      className="twist"
                      aria-label={closed.has(r.task.id) ? "Expand" : "Collapse"}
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
                      {r.children} more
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
        Drag a bar or its ends to change dates. Rows show the top-most task of each planning type; collapsing a row keeps its own bar.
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
  const { height, start, end, months, periods, rows, spans, rowOf, blocks, pct, zoom } = props;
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
              <b>{p.name}</b>
            </div>
          );
        })}
      <div className="rm-months" style={{ display: "block" }}>
        {months.map((m, i) => {
          const next = addMonths(m, 1);
          const label = new Date(m).toLocaleDateString(undefined, { month: zoom === "year" ? "short" : "long", timeZone: "UTC" });
          return (
            <span
              key={m}
              style={{ position: "absolute", top: 0, bottom: 0, left: `${pct(m)}%`, width: `${pct(next) - pct(m)}%`, borderLeft: i === 0 ? 0 : undefined }}
            >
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
            title={`${r.task.key} ${r.task.title}: ${iso(s.from)} to ${iso(s.to - day)}`}
            onPointerDown={(e) => {
              const rect = e.currentTarget.getBoundingClientRect();
              const mode = e.clientX - rect.left < 8 ? "start" : rect.right - e.clientX < 8 ? "end" : "move";
              e.currentTarget.setPointerCapture?.(e.pointerId);
              setDrag({ id: r.task.id, mode, x: e.clientX, dx: 0 });
            }}
          >
            {!s.faint && <i style={{ width: `${done}%` }} />}
            <span>{s.label ?? `${done}%`}</span>
          </div>
        );
      })}
      {today >= start && today < end && <div className="rm-today" style={{ left: `${pct(today)}%` }} title="Today" />}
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
          return ra && rb ? <span key={a + b}>{`${ra.key} blocks ${rb.key}. `}</span> : null;
        })}
      </div>
    </div>
  );
}
