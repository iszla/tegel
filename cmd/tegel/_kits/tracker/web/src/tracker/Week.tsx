import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { ChevronLeft, ChevronRight, Plus } from "lucide-react";
import { and, api, leaf, type Task, type Worklog } from "./api";
import { TypeIcon } from "./bits";
import { byId, useCatalog } from "./catalog";
import { useCrumb, useFormat } from "../workspace";
import { href, peekHref } from "./nav";
import { Picker, type Choice } from "./Picker";
import { projectColour } from "./colours";

const day = 86_400_000;
const iso = (ms: number) => new Date(ms).toISOString().slice(0, 10);
export const monday = (ms: number) => {
  const d = new Date(ms);
  const start = Date.UTC(d.getFullYear(), d.getMonth(), d.getDate());
  return start - ((new Date(start).getUTCDay() + 6) % 7) * day;
};

// parseDuration reads 90m, 1.5h, 1h 30m, 1:30 or a bare number of hours
// into minutes; "" is 0; null when it can't.
export function parseDuration(s: string): number | null {
  const x = s.trim().toLowerCase().replace(",", ".");
  if (!x) return 0;
  let m = x.match(/^(\d+):([0-5]\d)$/);
  if (m) return Number(m[1]) * 60 + Number(m[2]);
  m = x.match(/^(?:(\d+(?:\.\d+)?)\s*(?:h|t(?:im)?))?\s*(?:(\d+)\s*m(?:in)?)?$/);
  if (m && (m[1] || m[2])) return Math.round(Number(m[1] ?? 0) * 60 + Number(m[2] ?? 0));
  if (/^\d+(\.\d+)?$/.test(x)) return Math.round(Number(x) * 60);
  return null;
}

export function formatDuration(min: number): string {
  if (!min) return "";
  const h = Math.floor(min / 60);
  const m = min % 60;
  return [h && `${h} h`, m && `${m} min`].filter(Boolean).join(" ");
}

type RowKey = string; // "task:<id>" or "project:<id>"

// Week is My week: the caller's time per epic and day, edited in place.
// Epics logged this week are listed; "Add an epic" adds a row; each
// project with worklogs has a "No epic" row.
export function Week() {
  const { t } = useLingui();
  const { locale } = useFormat();
  useCrumb(t`My week`, t`Tracker`, "tracker/tasks");
  const { projects, types } = useCatalog();
  const typeOf = useMemo(() => byId(types), [types]);
  const [start, setStart] = useState(() => monday(Date.now()));
  const [entries, setEntries] = useState<Worklog[]>([]);
  const [tasks, setTasks] = useState<Map<string, Task>>(new Map());
  const [extra, setExtra] = useState<string[]>([]);
  const [adding, setAdding] = useState(false);
  const [error, setError] = useState("");
  const grid = useRef<HTMLTableElement>(null);
  const on = projects.filter((p) => p.worklogs && !p.archived);
  const days = Array.from({ length: 7 }, (_, i) => iso(start + i * day));

  const load = useCallback(async () => {
    try {
      const list = await api.myWorklogs(iso(start), iso(start + 6 * day));
      setEntries(list);
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, [start]);
  useEffect(() => void load(), [load]);

  const taskIds = [...new Set([...entries.filter((e) => e.taskId).map((e) => e.taskId!), ...extra])];
  const idKey = taskIds.join(",");
  useEffect(() => {
    const ids = idKey ? idKey.split(",") : [];
    if (ids.length === 0) return;
    api.query({ filter: leaf("id", ...ids), archived: true }).then(
      (found) => setTasks(new Map(found.map((x) => [x.id, x]))),
      () => undefined,
    );
  }, [idKey]);

  const weekend = entries.some((e) => days.indexOf(e.day) >= 5);
  const shown = weekend ? days : days.slice(0, 5);
  const rows: RowKey[] = [...taskIds.map((id) => `task:${id}`), ...on.map((p) => `project:${p.id}`)];
  const minutes = (row: RowKey, d: string) => {
    const [kind, id] = row.split(":");
    return entries.find((e) => e.day === d && (kind === "task" ? e.taskId === id : !e.taskId && e.projectId === id))?.minutes ?? 0;
  };
  const total = entries.reduce((n, e) => n + e.minutes, 0);

  const save = async (row: RowKey, d: string, value: number) => {
    const [kind, id] = row.split(":");
    try {
      await api.logTime(kind === "task" ? { day: d, taskId: id, minutes: value } : { day: d, projectId: id, minutes: value });
      await load();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const move = (r: number, c: number) => grid.current?.querySelector<HTMLInputElement>(`input[data-cell="${r}:${c}"]`)?.focus();

  const loadEpics = useCallback(
    async (q: string): Promise<Choice[]> => {
      const planning = types.filter((x) => x.planning).map((x) => x.id);
      if (planning.length === 0 || on.length === 0) return [];
      const parts = [leaf("type", ...planning), leaf("project", ...on.map((p) => p.id)), leaf("category", "todo", "in_progress", "blocked")];
      if (q.trim()) parts.push(leaf("text", q.trim()));
      const found = await api.query({ filter: and(...parts), limit: 30 });
      return found.filter((x) => !taskIds.includes(x.id)).map((x) => ({ id: x.id, label: `${x.key} ${x.title}`, icon: <TypeIcon type={typeOf.get(x.typeId)} /> }));
    },
    [types, on, taskIds, typeOf],
  );

  const weekday = new Intl.DateTimeFormat(locale, { weekday: "short", day: "numeric", month: "short", timeZone: "UTC" });
  const fmtDay = (d: string) => weekday.format(new Date(`${d}T00:00:00Z`));
  const sum = formatDuration(total) || "0 h";
  const thisWeek = start === monday(Date.now());

  return (
    <>
      <div className="page-head">
        <div>
          <h1>
            <Trans>My week</Trans>
          </h1>
          <p className="sub">
            {fmtDay(days[0])} – {fmtDay(days[6])} · <Trans>{sum} logged</Trans>
          </p>
        </div>
        <div className="actions">
          <div className="seg" role="group" aria-label={t`Week`}>
            <button type="button" aria-label={t`Previous week`} onClick={() => (setStart(start - 7 * day), setExtra([]))}>
              <ChevronLeft className="ic" />
            </button>
            <button type="button" className={thisWeek ? "on" : ""} onClick={() => (setStart(monday(Date.now())), setExtra([]))}>
              <Trans>This week</Trans>
            </button>
            <button type="button" aria-label={t`Next week`} onClick={() => (setStart(start + 7 * day), setExtra([]))}>
              <ChevronRight className="ic" />
            </button>
          </div>
        </div>
      </div>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      {on.length === 0 ? (
        <p className="muted">
          <Trans>No project logs time. A project's lead turns it on in the project's settings.</Trans>
        </p>
      ) : (
        <>
          <div className="tbl-wrap">
            <table className="tbl week-grid" ref={grid}>
              <thead>
                <tr>
                  <th>
                    <Trans>Epic</Trans>
                  </th>
                  {shown.map((d) => (
                    <th key={d} className="num">
                      {fmtDay(d)}
                    </th>
                  ))}
                  <th className="num">
                    <Trans>Total</Trans>
                  </th>
                </tr>
              </thead>
              <tbody>
                {rows.map((row, r) => {
                  const [kind, id] = row.split(":");
                  const it = kind === "task" ? tasks.get(id) : undefined;
                  const p = projects.find((x) => x.id === (it?.projectId ?? id));
                  const sum = shown.reduce((n, d) => n + minutes(row, d), 0);
                  return (
                    <tr key={row}>
                      <td>
                        <div className="tcell">
                          {kind === "task" ? (
                            <>
                              <TypeIcon type={it && typeOf.get(it.typeId)} />
                              <span className="key">{it?.key}</span>
                              <a className="title" href={it ? peekHref(it.key) : undefined}>
                                {it?.title ?? "…"}
                              </a>
                            </>
                          ) : (
                            <>
                              <span className="proj" style={{ background: projectColour(id) }}>
                                {p?.key.slice(0, 2)}
                              </span>
                              <span className="muted">
                                <Trans>No epic</Trans>
                              </span>
                            </>
                          )}
                          <span className="muted" style={{ fontSize: 12 }}>
                            {p?.name}
                          </span>
                        </div>
                      </td>
                      {shown.map((d, c) => (
                        <td key={d} className="num week-cell">
                          <Cell
                            value={minutes(row, d)}
                            cell={`${r}:${c}`}
                            label={`${kind === "task" ? (it?.key ?? "") : `${p?.name}, ${t`No epic`}`}, ${fmtDay(d)}`}
                            onSave={(v) => save(row, d, v)}
                            onMove={(dr, dc) => move(r + dr, c + dc)}
                          />
                        </td>
                      ))}
                      <td className="num">
                        <b>{formatDuration(sum)}</b>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
              <tfoot>
                <tr>
                  <td>
                    <Trans>Total</Trans>
                  </td>
                  {shown.map((d) => (
                    <td key={d} className="num">
                      {formatDuration(entries.filter((e) => e.day === d).reduce((n, e) => n + e.minutes, 0))}
                    </td>
                  ))}
                  <td className="num">
                    <b>{formatDuration(total)}</b>
                  </td>
                </tr>
              </tfoot>
            </table>
          </div>
          {/* Not in the table, which would cut the menu off. */}
          <div className="week-add">
            <span className="pick">
              <button type="button" className="btn btn-ghost" onClick={() => setAdding(!adding)}>
                <Plus className="ic" />
                <Trans>Add an epic</Trans>
              </button>
              {adding && (
                <Picker
                  choices={[]}
                  load={loadEpics}
                  onClose={() => setAdding(false)}
                  onPick={(id) => {
                    setAdding(false);
                    if (id) setExtra((x) => [...x, id]);
                  }}
                />
              )}
            </span>
          </div>
        </>
      )}
      <p className="muted" style={{ fontSize: 12, marginTop: 10 }}>
        <Trans>
          Time is logged per epic. Go to a cell, type 90m, 1.5h or 1h 30m, and press Enter. Empty a cell to take the time away. “No epic” is for tasks outside any epic.
        </Trans>
      </p>
    </>
  );
}

function Cell(props: { value: number; cell: string; label: string; onSave: (v: number) => void; onMove: (dr: number, dc: number) => void }) {
  const [text, setText] = useState(formatDuration(props.value));
  const [bad, setBad] = useState(false);
  useEffect(() => setText(formatDuration(props.value)), [props.value]);
  const commit = () => {
    const v = parseDuration(text);
    if (v === null || v > 24 * 60) return setBad(true);
    setBad(false);
    if (v !== props.value) props.onSave(v);
    else setText(formatDuration(v));
  };
  return (
    <input
      className={bad ? "input week-input bad" : "input week-input"}
      data-cell={props.cell}
      aria-label={props.label}
      aria-invalid={bad || undefined}
      value={text}
      onChange={(e) => setText(e.target.value)}
      onFocus={(e) => e.target.select()}
      onBlur={commit}
      onKeyDown={(e) => {
        const el = e.currentTarget;
        if (e.key === "Enter") (commit(), props.onMove(1, 0));
        else if (e.key === "Escape") (setText(formatDuration(props.value)), setBad(false), el.blur());
        else if (e.key === "ArrowDown") (e.preventDefault(), props.onMove(1, 0));
        else if (e.key === "ArrowUp") (e.preventDefault(), props.onMove(-1, 0));
        else if (e.key === "ArrowRight" && el.selectionStart === el.value.length) (e.preventDefault(), props.onMove(0, 1));
        else if (e.key === "ArrowLeft" && el.selectionEnd === 0) (e.preventDefault(), props.onMove(0, -1));
      }}
    />
  );
}

// LoggedRail is the task page's total time on an epic (no logging there:
// time is logged in My week).
export function LoggedRail({ task }: { task: Task }) {
  const { projects, types } = useCatalog();
  const [minutes, setMinutes] = useState<number | null>(null);
  const on = projects.find((p) => p.id === task.projectId)?.worklogs && types.find((x) => x.id === task.typeId)?.planning;
  useEffect(() => {
    if (on)
      api.worklogTotal(task.id).then(
        (r) => setMinutes(r.minutes),
        () => setMinutes(null),
      );
  }, [on, task.id, task.version]);
  if (!on || minutes === null) return null;
  return (
    <>
      <span className="label">
        <Trans>Logged</Trans>
      </span>
      <span className="val">
        {formatDuration(minutes) || (
          <span className="muted">
            <Trans>Nothing yet</Trans>
          </span>
        )}
        <a href={href({ name: "week" })} className="muted" style={{ fontSize: 12 }}>
          <Trans>My week</Trans>
        </a>
      </span>
    </>
  );
}
