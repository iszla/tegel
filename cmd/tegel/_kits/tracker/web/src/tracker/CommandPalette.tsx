import { useEffect, useMemo, useState, type ReactNode } from "react";
import { api, leaf, type SavedView, type Task } from "./api";
import { TypeIcon } from "./bits";
import { byId, useCatalog } from "./catalog";
import { BASE, href } from "./nav";
import { statusIcon } from "./Status";

type Item = { key: string; group: string; label: ReactNode; text: string; hint?: ReactNode; to?: string; run?: () => void };

const keyLike = /^[A-Za-z][A-Za-z0-9]{1,9}-\d+$/;

// CommandPalette jumps to a key, finds tasks and saved views, and runs
// commands (Ctrl/Cmd+K). Groups: tasks, views and places, commands.
export function CommandPalette(props: { onClose: () => void; onPick: (to: string) => void; onCreate: (title: string) => void; onShortcuts: () => void }) {
  const { onClose, onPick, onCreate, onShortcuts } = props;
  const { me, types, statuses, projects } = useCatalog();
  const typeOf = useMemo(() => byId(types), [types]);
  const statusOf = useMemo(() => byId(statuses), [statuses]);
  const [q, setQ] = useState("");
  const [found, setFound] = useState<Task[]>([]);
  const [views, setViews] = useState<SavedView[]>([]);
  const [active, setActive] = useState(0);

  useEffect(() => {
    api.views().then(setViews, () => undefined);
  }, []);
  useEffect(() => {
    const text = q.trim();
    if (text.length < 2) return setFound([]);
    let live = true;
    const timer = window.setTimeout(async () => {
      const tasks = await api.query({ filter: leaf("text", text), limit: 8 }).catch(() => []);
      if (live) setFound(tasks);
    }, 120);
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [q]);

  const text = q.trim();
  const low = text.toLowerCase();
  const items: Item[] = [];
  if (keyLike.test(text)) {
    const key = text.toUpperCase();
    items.push({ key: "open", group: "Tasks", label: `Open ${key}`, text: key, to: href({ name: "task", key }) });
  }
  for (const t of found) {
    items.push({
      key: t.id,
      group: "Tasks",
      text: t.title,
      label: (
        <>
          <TypeIcon type={typeOf.get(t.typeId)} />
          <span className="key">{t.key}</span>
          <span className="pal-title">{mark(t.title, text)}</span>
        </>
      ),
      hint: (
        <span className="status" style={{ marginLeft: "auto" }}>
          <span className={`st ${statusIcon(t.category)}`} />
          <span className="muted" style={{ fontSize: 12 }}>
            {statusOf.get(t.statusId)?.name}
          </span>
        </span>
      ),
      to: href({ name: "task", key: t.key }),
    });
  }
  const places: Item[] = [
    ...views.map((v) => ({
      key: v.id,
      group: "Views and places",
      text: v.name,
      label: v.name,
      hint: (
        <span className="muted" style={{ fontSize: 12, marginLeft: "auto" }}>
          {v.scope === "project" ? `${projects.find((p) => p.id === v.projectId)?.name ?? ""} view` : v.scope === "tenant" ? "Shared view" : "Your view"}
        </span>
      ),
      to: `${BASE}/tasks${v.query ? `?${v.query}` : ""}`,
    })),
    ...projects.map((p) => ({
      key: p.id,
      group: "Views and places",
      text: p.name,
      label: p.name,
      hint: (
        <span className="key" style={{ marginLeft: "auto" }}>
          {p.key}
        </span>
      ),
      to: `${BASE}/tasks?project=${encodeURIComponent(p.id)}`,
    })),
  ];
  const kbd = (k: string) => <span className="kbd">{k}</span>;
  const commands: Item[] = [
    {
      key: "create",
      group: "Commands",
      text: "create task",
      label: text && !keyLike.test(text) ? `Create task named “${text}”` : "Create task",
      hint: kbd("C"),
      run: () => onCreate(keyLike.test(text) ? "" : text),
    },
    { key: "inbox", group: "Commands", text: "go to inbox", label: "Go to inbox", hint: kbd("G I"), to: href({ name: "inbox" }) },
    { key: "list", group: "Commands", text: "go to all tasks", label: "Go to all tasks", hint: kbd("G L"), to: `${BASE}/tasks` },
    { key: "mine", group: "Commands", text: "my open tasks", label: "My open tasks", to: `${BASE}/tasks?mine=1&category=in_progress` },
    { key: "boards", group: "Commands", text: "go to boards", label: "Go to boards", hint: kbd("G B"), to: href({ name: "boards" }) },
    { key: "keys", group: "Commands", text: "keyboard shortcuts", label: "Keyboard shortcuts", hint: kbd("?"), run: onShortcuts },
  ];
  if (me.admin || me.canCreateProjects)
    commands.push({ key: "admin", group: "Commands", text: "admin projects statuses members", label: "Admin", to: href({ name: "admin" }) });
  items.push(...places.filter((c) => low && c.text.toLowerCase().includes(low)).slice(0, 5));
  items.push(...commands.filter((c) => !low || c.key === "create" || c.text.includes(low)));
  const current = Math.min(active, items.length - 1);
  const pick = (it: Item) => (it.run ? it.run() : it.to && onPick(it.to));

  let last = "";
  return (
    <div className="overlay" onClick={onClose}>
      <div className="dialog palette" role="dialog" aria-label="Command palette" onClick={(e) => e.stopPropagation()}>
        <div className="pal-input">
          <input
            autoFocus
            value={q}
            aria-label="Search, a key or a command"
            placeholder="Search, type a key like BE-12, or a command"
            onChange={(e) => {
              setQ(e.target.value);
              setActive(0);
            }}
            onKeyDown={(e) => {
              if (e.key === "Escape") onClose();
              if (e.key === "ArrowDown") (e.preventDefault(), setActive((current + 1) % items.length));
              if (e.key === "ArrowUp") (e.preventDefault(), setActive((current - 1 + items.length) % items.length));
              if (e.key === "Enter" && items[current]) pick(items[current]);
            }}
          />
          <span className="kbd">Esc</span>
        </div>
        <div className="pal-list" role="listbox">
          {items.map((it, i) => {
            const head = it.group !== last ? <div className="pal-group">{it.group}</div> : null;
            last = it.group;
            return (
              <div key={it.group + it.key}>
                {head}
                <div
                  role="option"
                  aria-selected={i === current}
                  className={i === current ? "pal-item on" : "pal-item"}
                  onMouseEnter={() => setActive(i)}
                  onClick={() => pick(it)}
                >
                  {it.label}
                  {it.hint}
                </div>
              </div>
            );
          })}
        </div>
        <div className="pal-foot">
          <span>
            <span className="kbd">↑</span> <span className="kbd">↓</span> move
          </span>
          <span>
            <span className="kbd">Enter</span> open
          </span>
          <span>
            <span className="kbd">KEY-12</span> jump to a key
          </span>
          <span style={{ marginLeft: "auto" }}>
            <span className="kbd">?</span> all shortcuts
          </span>
        </div>
      </div>
    </div>
  );
}

// mark bolds the first match of q in s.
function mark(s: string, q: string): ReactNode {
  const i = q ? s.toLowerCase().indexOf(q.toLowerCase()) : -1;
  if (i < 0) return s;
  return (
    <>
      {s.slice(0, i)}
      <b>{s.slice(i, i + q.length)}</b>
      {s.slice(i + q.length)}
    </>
  );
}
