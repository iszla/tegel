import { useCallback, useEffect, useMemo, useState } from "react";
import { Check, ExternalLink, Settings2, X } from "lucide-react";
import { api, type InboxEntry, type InboxPref } from "./api";
import { Avatar } from "./bits";
import { useCatalog } from "./catalog";
import { useLive } from "./live";
import { go, href } from "./nav";
import { useNames } from "./people";
import { TaskDetail } from "./TaskDetail";

// Marking read here pushes nothing over live, so the badge hears it this way.
const unreadChanged = "tracker:unread";

export const what: Record<string, string> = {
  "tracker.mention": "mentioned you",
  "tracker.assigned": "assigned this to you",
  "tracker.comment": "commented",
  "tracker.watched": "changed it",
};

// keyOf splits "BE-12 Title" (the resolver's title) into key and title.
export const keyOf = (t: string) => {
  const i = t.indexOf(" ");
  return i > 0 ? [t.slice(0, i), t.slice(i + 1)] : [t, ""];
};

// Inbox lists notifications (unread first by default) beside the task
// of the one picked, as a panel. Opening one marks it read. j/k move, e
// marks read, Enter opens the full page.
export function Inbox() {
  const { me } = useCatalog();
  const [unreadOnly, setUnreadOnly] = useState(true);
  const [entries, setEntries] = useState<InboxEntry[]>([]);
  const [unread, setUnread] = useState(0);
  const [next, setNext] = useState("");
  const [at, setAt] = useState<string>("");
  const [settings, setSettings] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      const page = await api.inbox(unreadOnly);
      setEntries(page.entries ?? []);
      setNext(page.next);
      setUnread(page.unread);
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, [unreadOnly]);
  useEffect(() => {
    void load();
  }, [load]);
  useLive(
    [`user:${me.id}`],
    () => void load(),
    () => void load(),
  );

  const name = useNames(useMemo(() => entries.map((e) => e.actor).filter(Boolean), [entries]));
  const current = entries.find((e) => e.id === at);

  const open = useCallback(async (e: InboxEntry) => {
    setAt(e.id);
    if (!e.read) {
      setEntries((list) => list.map((x) => (x.id === e.id ? { ...x, read: true } : x)));
      setUnread((n) => Math.max(0, n - 1));
      await api.markRead(e.id).catch(() => undefined);
      window.dispatchEvent(new Event(unreadChanged));
    }
  }, []);

  useEffect(() => {
    const onKey = (ev: KeyboardEvent) => {
      const t = ev.target as HTMLElement;
      if (t.closest("input, textarea, select, [contenteditable]") || ev.ctrlKey || ev.metaKey || ev.altKey) return;
      const i = entries.findIndex((e) => e.id === at);
      if (ev.key === "j" && entries[i + 1]) void open(entries[i + 1]);
      else if (ev.key === "k" && i > 0) void open(entries[i - 1]);
      else if (ev.key === "e" && current) void open(current);
      else if (ev.key === "Enter" && current?.available) go(current.link);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [entries, at, current, open]);

  const groups = useMemo(() => {
    const today = new Date().toDateString();
    const yesterday = new Date(Date.now() - 864e5).toDateString();
    const out: { label: string; items: InboxEntry[] }[] = [];
    for (const e of entries) {
      const d = new Date(e.updated).toDateString();
      const label = d === today ? "Today" : d === yesterday ? "Yesterday" : "Earlier";
      if (out[out.length - 1]?.label !== label) out.push({ label, items: [] });
      out[out.length - 1].items.push(e);
    }
    return out;
  }, [entries]);

  const taskKey = current?.available ? keyOf(current.title)[0] : "";

  return (
    <div className="inbox inbox-page">
      <div className="inbox-list">
        <div className="inbox-head">
          <div className="seg" role="group" aria-label="Show">
            <button type="button" className={unreadOnly ? "on" : ""} aria-pressed={unreadOnly} onClick={() => setUnreadOnly(true)}>
              Unread {unread > 0 && unread}
            </button>
            <button type="button" className={!unreadOnly ? "on" : ""} aria-pressed={!unreadOnly} onClick={() => setUnreadOnly(false)}>
              All
            </button>
          </div>
          <div className="actions">
            <button
              type="button"
              className="btn btn-ghost"
              disabled={unread === 0}
              onClick={async () => {
                await api.markAllRead();
                window.dispatchEvent(new Event(unreadChanged));
                await load();
              }}
            >
              Mark all read
            </button>
            <button
              type="button"
              className="btn btn-ghost btn-icon"
              aria-label="Notification settings"
              onClick={() => setSettings(!settings)}
              aria-expanded={settings}
            >
              <Settings2 className="ic" />
            </button>
          </div>
        </div>
        {settings && <Prefs onClose={() => setSettings(false)} />}
        {error && (
          <p role="alert" className="form-error" style={{ padding: "0 16px" }}>
            {error}
          </p>
        )}
        {entries.length === 0 && <div className="empty">{unreadOnly ? "Nothing unread. Everything you're told about shows here." : "Nothing yet."}</div>}
        {groups.map((g) => (
          <div key={g.label}>
            <div className="group-label" style={{ paddingTop: 14 }}>
              {g.label}
            </div>
            {g.items.map((e) => {
              const [key, title] = keyOf(e.title);
              return (
                <button
                  key={e.id}
                  type="button"
                  className={`inbox-item${e.id === at ? " on" : ""}`}
                  style={e.available ? undefined : { opacity: 0.7 }}
                  onClick={() => void open(e)}
                >
                  {e.read ? <span className="read-dot" /> : <span className="unread-dot" aria-label="Unread" />}
                  <Avatar id={e.actor} name={name(e.actor)} large />
                  <span className="inbox-text">
                    <span className="inbox-line">
                      {e.available ? (
                        <>
                          <span className="key">{key}</span>
                          <b className="inbox-title">{title}</b>
                        </>
                      ) : (
                        <span className="muted">No longer available</span>
                      )}
                      <span className="muted inbox-time">{time(e.updated)}</span>
                    </span>
                    <span className="what">
                      {e.available ? (
                        <>
                          <b>{name(e.actor) || "Someone"}</b> {what[e.kind] ?? "changed it"}
                        </>
                      ) : (
                        "You can't see this task any more"
                      )}
                      {e.count > 1 && <span className="count-badge">{e.count} updates</span>}
                    </span>
                  </span>
                </button>
              );
            })}
          </div>
        ))}
        {next && (
          <button
            type="button"
            className="btn btn-ghost"
            style={{ margin: 12 }}
            onClick={async () => {
              const page = await api.inbox(unreadOnly, next);
              setEntries((l) => [...l, ...(page.entries ?? [])]);
              setNext(page.next);
            }}
          >
            Load more
          </button>
        )}
        <div className="pal-foot" style={{ borderTop: 0, background: "transparent", padding: 16 }}>
          <span>
            <span className="kbd">J</span> <span className="kbd">K</span> move
          </span>
          <span>
            <span className="kbd">E</span> read
          </span>
          <span>
            <span className="kbd">Enter</span> open
          </span>
        </div>
      </div>
      <div className="inbox-detail">
        {current && taskKey ? (
          <>
            <div className="panel-top">
              <span className="key">{taskKey}</span>
              {current.count > 1 && <span className="muted">{current.count} updates</span>}
              <div className="actions">
                <a href={href({ name: "task", key: taskKey })} className="btn btn-ghost btn-icon" aria-label="Open as full page">
                  <ExternalLink className="ic" />
                </a>
                <button type="button" className="btn btn-ghost btn-icon" aria-label="Close" onClick={() => setAt("")}>
                  <X className="ic" />
                </button>
              </div>
            </div>
            <div className="panel-body">
              <div style={{ maxWidth: 760 }}>
                <TaskDetail key={taskKey} taskKey={taskKey} mode="panel" />
              </div>
            </div>
          </>
        ) : (
          <div className="empty">
            <Check className="ic" /> Pick a notification to see its task here.
          </div>
        )}
      </div>
    </div>
  );
}

export function time(iso: string): string {
  const d = new Date(iso);
  if (d.toDateString() === new Date().toDateString()) return d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
  return d.toLocaleDateString(undefined, { day: "numeric", month: "short" });
}

// Prefs turns kinds of notifications on and off.
function Prefs({ onClose }: { onClose: () => void }) {
  const [prefs, setPrefs] = useState<InboxPref[]>([]);
  useEffect(() => {
    api.inboxPrefs().then(setPrefs, () => undefined);
  }, []);
  return (
    <div className="inbox-prefs">
      <div className="inbox-line">
        <b>Tell me about</b>
        <button type="button" className="btn btn-ghost btn-icon" style={{ marginLeft: "auto" }} aria-label="Close settings" onClick={onClose}>
          <X className="ic" />
        </button>
      </div>
      {prefs.map((p) => (
        <label key={p.id} className="check">
          <input
            type="checkbox"
            checked={p.on}
            onChange={async (e) => {
              const on = e.target.checked;
              setPrefs((l) => l.map((x) => (x.id === p.id ? { ...x, on } : x)));
              await api.setInboxPref(p.id, on);
            }}
          />
          {p.name}
        </label>
      ))}
    </div>
  );
}

// useUnread is the live unread count for the sidebar badge.
export function useUnread(me: string): number {
  const [n, setN] = useState(0);
  const load = useCallback(() => void api.unread().then(setN, () => undefined), []);
  useEffect(() => {
    load();
    window.addEventListener(unreadChanged, load);
    return () => window.removeEventListener(unreadChanged, load);
  }, [load]);
  useLive(me ? [`user:${me}`] : [], load, load);
  return n;
}
