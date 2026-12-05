import { useEffect, useMemo, useState } from "react";
import { and, api, leaf, type InboxEntry, type Task, type Worklog } from "./api";
import { Avatar, NoProjects, TypeIcon } from "./bits";
import { byId, useCatalog } from "./catalog";
import { keyOf, time, what } from "./Inbox";
import { href } from "./nav";
import { useNames } from "./people";
import { usePeriods } from "./Planning";
import { statusIcon } from "./Status";
import { formatDuration, monday } from "./Week";

const day = 86_400_000;
const iso = (ms: number) => new Date(ms).toISOString().slice(0, 10);
const utc = (d: string) => Date.parse(`${d}T00:00:00Z`);
const open = ["in_progress", "blocked", "todo"] as const;
const groupName: Record<string, string> = { in_progress: "In progress", blocked: "Blocked", todo: "To do" };
const short = (d: string) => new Date(utc(d)).toLocaleDateString(undefined, { day: "numeric", month: "short", timeZone: "UTC" });

function greeting(now: Date): string {
  const h = now.getHours();
  return h < 5 ? "Good evening" : h < 12 ? "Good morning" : h < 18 ? "Good afternoon" : "Good evening";
}

function done(t: Task): number {
  const p = t.progress;
  if (p.points > 0) return p.donePoints / p.points;
  if (p.total > 0) return p.done / p.total;
  return t.category === "done" ? 1 : 0;
}

// Home is where a person starts: their open tasks by status, what they
// should break down, initiatives, recent activity and their week.
export function Home() {
  const { me, types, projects } = useCatalog();
  const typeOf = useMemo(() => byId(types), [types]);
  const periods = usePeriods();
  const [mine, setMine] = useState<Task[] | null>(null);
  const [breakdown, setBreakdown] = useState<Task[]>([]);
  const [initiatives, setInitiatives] = useState<Task[]>([]);
  const [activity, setActivity] = useState<InboxEntry[]>([]);
  const [logged, setLogged] = useState<Worklog[]>([]);
  const [error, setError] = useState("");
  const now = new Date();
  const week = monday(now.getTime());

  const planning = useMemo(() => types.filter((t) => t.planning), [types]);
  const top = useMemo(() => {
    const min = Math.min(...planning.map((t) => t.level));
    return planning.filter((t) => t.level === min).map((t) => t.id);
  }, [planning]);
  const below = useMemo(() => planning.filter((t) => !top.includes(t.id)).map((t) => t.id), [planning, top]);

  useEffect(() => {
    const fail = (e: unknown) => setError((e as Error).message);
    api.query({ filter: and(leaf("assignee", me.id), leaf("category", ...open)), limit: 200 }).then(setMine, fail);
    api.inbox(false).then(
      (p) => setActivity((p.entries ?? []).filter((e) => e.available).slice(0, 5)),
      () => undefined,
    );
    api.myWorklogs(iso(week), iso(week + 4 * day)).then(setLogged, () => undefined);
  }, [me.id, week]);
  useEffect(() => {
    if (top.length > 0) api.query({ filter: and(leaf("type", ...top), leaf("category", ...open)), limit: 5 }).then(setInitiatives, () => undefined);
    if (below.length > 0)
      api.query({ filter: and(leaf("type", ...below), leaf("assignee", me.id), leaf("category", ...open)), limit: 200 }).then(
        (l) => setBreakdown(l.filter((t) => t.progress.total === 0 && t.progress.hidden === 0).slice(0, 5)),
        () => undefined,
      );
  }, [top, below, me.id]);

  const name = useNames(activity.map((a) => a.actor));
  const today = now.getTime();
  const period = periods.find((p) => utc(p.start) <= today && today < utc(p.end) + day);
  const periodText = period
    ? `${period.name}, week ${Math.floor((today - utc(period.start)) / (7 * day)) + 1} of ${Math.ceil((utc(period.end) + day - utc(period.start)) / (7 * day))}`
    : "";
  const dateText = now.toLocaleDateString(undefined, { weekday: "long", day: "numeric", month: "long" });
  const perDay = Array.from({ length: 5 }, (_, i) => logged.filter((l) => l.day === iso(week + i * day)).reduce((s, l) => s + l.minutes, 0));
  const total = perDay.reduce((a, b) => a + b, 0);
  const tallest = Math.max(8 * 60, ...perDay);
  const dayNames = Array.from({ length: 5 }, (_, i) => new Date(week + i * day).toLocaleDateString(undefined, { weekday: "short", timeZone: "UTC" }));
  const worklogs = projects.some((p) => p.worklogs && !p.archived);

  if (projects.length === 0) return <NoProjects />;
  return (
    <>
      <div className="page-head">
        <div>
          <h1>
            {greeting(now)}, {me.name.split(" ")[0]}
          </h1>
          <p className="sub">{[dateText, periodText].filter(Boolean).join(" · ")}</p>
        </div>
      </div>
      {error && <p className="form-error">{error}</p>}
      <div className="home-grid">
        <div className="stack-v">
          <section className="section" aria-labelledby="mywork">
            <div className="section-head">
              <h2 id="mywork">My work</h2>
              {mine && (
                <span className="muted">
                  {mine.length} {mine.length === 1 ? "task" : "tasks"} assigned to you
                </span>
              )}
              <div className="actions">
                <a href={`${href({ name: "list" })}?mine=1`}>Open as list</a>
              </div>
            </div>
            {mine?.length === 0 && <p className="empty-row muted">Nothing assigned to you.</p>}
            {open.map((c) => {
              const group = (mine ?? []).filter((t) => t.category === c);
              if (group.length === 0) return null;
              return (
                <div key={c}>
                  <div className="group-label">
                    <span className={`st ${statusIcon(c)}`} />
                    {groupName[c]} <span className="muted">{group.length}</span>
                  </div>
                  {group.map((t) => (
                    <a key={t.id} href={href({ name: "task", key: t.key })} className="row">
                      <TypeIcon type={typeOf.get(t.typeId)} />
                      <span className="key">{t.key}</span>
                      <span className="title">{t.title}</span>
                      {t.blockers > 0 && <span className="hint-blocked">blocked by {t.blockers}</span>}
                      {(t.labels ?? []).slice(0, 1).map((l) => (
                        <span key={l} className="meta tag">
                          {l}
                        </span>
                      ))}
                      {t.estimate > 0 && <span className="meta est">{t.estimate}</span>}
                      {t.due && (
                        <span className="meta muted" style={{ fontSize: 12 }}>
                          due {short(t.due)}
                        </span>
                      )}
                    </a>
                  ))}
                </div>
              );
            })}
          </section>
          {breakdown.length > 0 && (
            <section className="section" aria-labelledby="breakdown">
              <div className="section-head">
                <h2 id="breakdown">Needs breakdown</h2>
                <span className="muted">Yours, with no tasks yet</span>
              </div>
              {breakdown.map((t, i) => (
                <a key={t.id} href={href({ name: "task", key: t.key })} className="row" style={i === 0 ? { borderTop: 0 } : undefined}>
                  <TypeIcon type={typeOf.get(t.typeId)} />
                  <span className="key">{t.key}</span>
                  <span className="title">{t.title}</span>
                  <span className="meta muted" style={{ fontSize: 12 }}>
                    no tasks yet
                  </span>
                </a>
              ))}
            </section>
          )}
        </div>
        <div className="stack-v">
          {initiatives.length > 0 && (
            <section className="section" aria-labelledby="inis">
              <div className="section-head">
                <h2 id="inis">{typeOf.get(top[0])?.name ?? "Initiative"}s</h2>
                <div className="actions">
                  <a href={href({ name: "roadmap" })}>Roadmap</a>
                </div>
              </div>
              {initiatives.map((t) => {
                const pct = Math.round(done(t) * 100);
                return (
                  <a key={t.id} href={href({ name: "task", key: t.key })} className="ini" style={{ display: "block" }}>
                    <div className="ini-top">
                      <TypeIcon type={typeOf.get(t.typeId)} />
                      <span className="key">{t.key}</span>
                      {t.title}
                    </div>
                    <div className="ini-meta">
                      <span className="bar">
                        <i style={{ width: `${pct}%` }} />
                      </span>
                      <span className="num">{pct}%</span>
                      {t.progress.hidden > 0 && <span>+{t.progress.hidden} hidden</span>}
                    </div>
                  </a>
                );
              })}
            </section>
          )}
          <section className="section" aria-labelledby="recent">
            <div className="section-head">
              <h2 id="recent">Recent activity</h2>
              <span className="muted">from your inbox</span>
              <div className="actions">
                <a href={href({ name: "inbox" })}>Inbox</a>
              </div>
            </div>
            {activity.length === 0 && <p className="empty-row muted">Nothing yet.</p>}
            {activity.map((e, i) => {
              const [key, title] = keyOf(e.title);
              return (
                <a key={e.id} href={e.link} className="act" style={i === 0 ? { borderTop: 0 } : undefined}>
                  <Avatar id={e.actor} name={name(e.actor)} />
                  <div>
                    <b>{name(e.actor) || "Someone"}</b> {what[e.kind] ?? "changed"} <span className="key">{key}</span> {title}
                    <div className="muted">{time(e.updated)}</div>
                  </div>
                </a>
              );
            })}
          </section>
          {worklogs && (
            <section className="section" aria-labelledby="week">
              <div className="section-head">
                <h2 id="week">My week</h2>
                <span className="muted num">{formatDuration(total) || "0h"} logged</span>
                <div className="actions">
                  <a href={href({ name: "week" })}>Log time</a>
                </div>
              </div>
              <div className="week" role="img" aria-label={`Hours per day: ${dayNames.map((d, i) => `${d} ${formatDuration(perDay[i]) || "0h"}`).join(", ")}`}>
                {perDay.map((m, i) => (
                  <div key={i} title={`${dayNames[i]}: ${formatDuration(m) || "0h"}`}>
                    <i style={{ height: Math.max(2, Math.round((m / tallest) * 80)), opacity: m ? undefined : 0.3 }} />
                    <span>{dayNames[i]}</span>
                  </div>
                ))}
              </div>
            </section>
          )}
        </div>
      </div>
    </>
  );
}
