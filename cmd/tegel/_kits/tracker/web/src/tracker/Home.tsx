import { useEffect, useMemo, useState } from "react";
import { Plural, Trans, useLingui } from "@lingui/react/macro";
import { useFormat } from "../workspace";
import { and, api, leaf, type Task, type Worklog } from "./api";
import { NoProjects, TypeIcon } from "./bits";
import { byId, Tracker, useCatalog } from "./catalog";
import { href } from "./nav";
import { usePeriods } from "./Planning";
import { statusIcon } from "./Status";
import { formatDuration, monday } from "./Week";

const day = 86_400_000;
const duration = (minutes: number) => formatDuration(minutes) || "0 h";
const iso = (ms: number) => new Date(ms).toISOString().slice(0, 10);
const utc = (d: string) => Date.parse(`${d}T00:00:00Z`);
const open = ["in_progress", "blocked", "todo"] as const;

function done(t: Task): number {
  const p = t.progress;
  if (p.points > 0) return p.donePoints / p.points;
  if (p.total > 0) return p.done / p.total;
  return t.category === "done" ? 1 : 0;
}

// The tracker's parts of the first page. Each is its own tree, so they are
// wrapped here.
export const MyWork = () => (
  <Tracker>
    <Mine />
  </Tracker>
);
export const NeedsBreakdown = () => (
  <Tracker>
    <Breakdown />
  </Tracker>
);
export const Initiatives = () => (
  <Tracker>
    <Top />
  </Tracker>
);
export const WeekPart = () => (
  <Tracker>
    <Logged />
  </Tracker>
);

// usePlanning is the planning types: those of the top level and those below.
function usePlanning() {
  const { types } = useCatalog();
  return useMemo(() => {
    const planning = types.filter((t) => t.planning);
    const min = Math.min(...planning.map((t) => t.level));
    return { top: planning.filter((t) => t.level === min).map((t) => t.id), below: planning.filter((t) => t.level !== min).map((t) => t.id) };
  }, [types]);
}

function usePeriodText(): string {
  const { t } = useLingui();
  const today = Date.now();
  const period = usePeriods().find((p) => utc(p.start) <= today && today < utc(p.end) + day);
  if (!period) return "";
  const week = Math.floor((today - utc(period.start)) / (7 * day)) + 1;
  const weeks = Math.ceil((utc(period.end) + day - utc(period.start)) / (7 * day));
  return t`${period.name}, week ${week} of ${weeks}`;
}

// Mine is the reader's open tasks by status.
function Mine() {
  const { t } = useLingui();
  const f = useFormat();
  const { me, types, projects } = useCatalog();
  const typeOf = useMemo(() => byId(types), [types]);
  const [mine, setMine] = useState<Task[] | null>(null);
  const [error, setError] = useState("");
  const period = usePeriodText();
  useEffect(() => {
    api.query({ filter: and(leaf("assignee", me.id), leaf("category", ...open)), limit: 200 }).then(setMine, (e: Error) => setError(e.message));
  }, [me.id]);
  if (projects.length === 0) return <NoProjects />;
  const groups = { in_progress: t`In progress`, blocked: t`Blocked`, todo: t`To do` };
  return (
    <section className="section" aria-labelledby="mywork">
      <div className="section-head">
        <h2 id="mywork">
          <Trans>My tasks</Trans>
        </h2>
        <span className="muted">
          {mine && <Plural value={mine.length} one="# open" other="# open" />}
          {mine && period && " · "}
          {period}
        </span>
        <div className="actions">
          <a href={`${href({ name: "list" })}?mine=1`}>
            <Trans>Open as list</Trans>
          </a>
        </div>
      </div>
      {error && <p className="form-error empty-row">{error}</p>}
      {mine?.length === 0 && (
        <p className="empty-row muted">
          <Trans>No tasks are given to you.</Trans>
        </p>
      )}
      {open.map((c) => {
        const group = (mine ?? []).filter((x) => x.category === c);
        if (group.length === 0) return null;
        return (
          <div key={c}>
            <div className="group-label">
              <span className={`st ${statusIcon(c)}`} />
              {groups[c]} <span className="muted">{group.length}</span>
            </div>
            {group.map((x) => (
              <a key={x.id} href={href({ name: "task", key: x.key })} className="row">
                <TypeIcon type={typeOf.get(x.typeId)} />
                <span className="key">{x.key}</span>
                <span className="title">{x.title}</span>
                {x.blockers > 0 && (
                  <span className="hint-blocked">
                    <Trans>blocked by {x.blockers}</Trans>
                  </span>
                )}
                {(x.labels ?? []).slice(0, 1).map((l) => (
                  <span key={l} className="meta tag">
                    {l}
                  </span>
                ))}
                {x.estimate > 0 && <span className="meta est">{f.number(x.estimate)}</span>}
                {x.due && (
                  <span className="meta muted" style={{ fontSize: 12 }}>
                    <Trans>due {f.shortDate(x.due)}</Trans>
                  </span>
                )}
              </a>
            ))}
          </div>
        );
      })}
    </section>
  );
}

// Breakdown is the reader's larger tasks with nothing under them yet.
function Breakdown() {
  const { me, types } = useCatalog();
  const typeOf = useMemo(() => byId(types), [types]);
  const { below } = usePlanning();
  const [tasks, setTasks] = useState<Task[]>([]);
  useEffect(() => {
    if (below.length > 0)
      api.query({ filter: and(leaf("type", ...below), leaf("assignee", me.id), leaf("category", ...open)), limit: 200 }).then(
        (l) => setTasks(l.filter((x) => x.progress.total === 0 && x.progress.hidden === 0).slice(0, 5)),
        () => undefined,
      );
  }, [below, me.id]);
  if (tasks.length === 0) return null;
  return (
    <section className="section" aria-labelledby="breakdown">
      <div className="section-head">
        <h2 id="breakdown">
          <Trans>Needs breakdown</Trans>
        </h2>
        <span className="muted">
          <Trans>Yours, with no tasks yet</Trans>
        </span>
      </div>
      {tasks.map((x) => (
        <a key={x.id} href={href({ name: "task", key: x.key })} className="row">
          <TypeIcon type={typeOf.get(x.typeId)} />
          <span className="key">{x.key}</span>
          <span className="title">{x.title}</span>
        </a>
      ))}
    </section>
  );
}

// Top is how far the largest open work has come.
function Top() {
  const f = useFormat();
  const { types } = useCatalog();
  const typeOf = useMemo(() => byId(types), [types]);
  const { top } = usePlanning();
  const [tasks, setTasks] = useState<Task[]>([]);
  useEffect(() => {
    if (top.length > 0) api.query({ filter: and(leaf("type", ...top), leaf("category", ...open)), limit: 5 }).then(setTasks, () => undefined);
  }, [top]);
  if (tasks.length === 0) return null;
  return (
    <section className="section" aria-labelledby="inis">
      <div className="section-head">
        <h2 id="inis">
          <Trans>The big picture</Trans>
        </h2>
        <div className="actions">
          <a href={href({ name: "roadmap" })}>
            <Trans>Roadmap</Trans>
          </a>
        </div>
      </div>
      {tasks.map((x) => {
        const pct = Math.round(done(x) * 100);
        return (
          <a key={x.id} href={href({ name: "task", key: x.key })} className="ini" style={{ display: "block" }}>
            <div className="ini-top">
              <TypeIcon type={typeOf.get(x.typeId)} />
              <span className="key">{x.key}</span>
              {x.title}
            </div>
            <div className="ini-meta">
              <span className="bar">
                <i style={{ width: `${pct}%` }} />
              </span>
              <span className="num">{f.percent(pct / 100)}</span>
              {x.progress.hidden > 0 && (
                <span>
                  <Trans>+{x.progress.hidden} hidden</Trans>
                </span>
              )}
            </div>
          </a>
        );
      })}
    </section>
  );
}

// Logged is the hours the reader logged this week.
function Logged() {
  const { t } = useLingui();
  const f = useFormat();
  const { projects } = useCatalog();
  const on = projects.some((p) => p.worklogs && !p.archived);
  const [logged, setLogged] = useState<Worklog[]>([]);
  const week = monday(Date.now());
  useEffect(() => {
    if (on) api.myWorklogs(iso(week), iso(week + 6 * day)).then(setLogged, () => undefined);
  }, [on, week]);
  if (!on) return null;
  const all = Array.from({ length: 7 }, (_, i) => logged.filter((l) => l.day === iso(week + i * day)).reduce((s, l) => s + l.minutes, 0));
  const perDay = all[5] || all[6] ? all : all.slice(0, 5); // the weekend only when somebody worked
  const total = duration(perDay.reduce((a, b) => a + b, 0));
  const tallest = Math.max(8 * 60, ...perDay);
  const weekday = new Intl.DateTimeFormat(f.locale, { weekday: "short", timeZone: "UTC" });
  const dayNames = perDay.map((_, i) => weekday.format(week + i * day));
  const hours = perDay.map((m, i) => `${dayNames[i]} ${duration(m)}`).join(", ");
  return (
    <section className="section" aria-labelledby="week">
      <div className="section-head">
        <h2 id="week">
          <Trans>My week</Trans>
        </h2>
        <span className="muted num">
          <Trans>{total} logged</Trans>
        </span>
        <div className="actions">
          <a href={href({ name: "week" })}>
            <Trans>Log time</Trans>
          </a>
        </div>
      </div>
      <div className="week" role="img" aria-label={t`Hours per day: ${hours}`}>
        {perDay.map((m, i) => (
          <div key={i} title={`${dayNames[i]}: ${duration(m)}`}>
            <i style={{ height: Math.max(2, Math.round((m / tallest) * 80)), opacity: m ? undefined : 0.3 }} />
            <span>{dayNames[i]}</span>
          </div>
        ))}
      </div>
    </section>
  );
}
