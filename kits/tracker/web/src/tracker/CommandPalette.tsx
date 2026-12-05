import { useEffect, useState } from "react";
import { api, leaf, type Task } from "./api";
import { useCatalog } from "./catalog";
import { BASE, href } from "./nav";

type Item = { label: string; hint?: string; to: string };

const keyLike = /^[A-Za-z][A-Za-z0-9]{1,9}-\d+$/;

// CommandPalette jumps to a task by key, finds tasks by text and runs
// navigation commands, all from the keyboard (Ctrl/Cmd+K).
export function CommandPalette({ onClose, onPick }: { onClose: () => void; onPick: (to: string) => void }) {
  const { me } = useCatalog();
  const [q, setQ] = useState("");
  const [found, setFound] = useState<Task[]>([]);
  const [active, setActive] = useState(0);

  useEffect(() => {
    const text = q.trim();
    if (text.length < 2) return setFound([]);
    let live = true;
    const timer = window.setTimeout(async () => {
      try {
        const tasks = await api.query({ filter: leaf("text", text), limit: 8 });
        if (live) setFound(tasks);
      } catch {
        // searching is best effort
      }
    }, 120);
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [q]);

  const text = q.trim();
  const items: Item[] = [];
  if (keyLike.test(text)) items.push({ label: `Open ${text.toUpperCase()}`, to: href({ name: "task", key: text.toUpperCase() }) });
  for (const t of found) items.push({ label: `${t.key} ${t.title}`, to: href({ name: "task", key: t.key }) });
  const commands: Item[] = [
    { label: "All tasks", to: BASE },
    { label: "My open tasks", to: `${BASE}?mine=1&category=in_progress` },
    { label: "Top-level work", to: `${BASE}?top=1` },
    { label: "Boards", to: href({ name: "boards" }) },
  ];
  if (me.admin || me.canCreateProjects) commands.push({ label: "Admin", hint: "projects, statuses, members", to: href({ name: "admin" }) });
  items.push(...commands.filter((c) => !text || c.label.toLowerCase().includes(text.toLowerCase())));
  const current = Math.min(active, items.length - 1);

  return (
    <div className="tracker-overlay" onClick={onClose}>
      <div className="tracker-palette" role="dialog" aria-label="Command palette" onClick={(e) => e.stopPropagation()}>
        <input
          autoFocus
          value={q}
          placeholder="Task key, words to search, or a command"
          onChange={(e) => {
            setQ(e.target.value);
            setActive(0);
          }}
          onKeyDown={(e) => {
            if (e.key === "Escape") onClose();
            if (e.key === "ArrowDown") (e.preventDefault(), setActive((current + 1) % items.length));
            if (e.key === "ArrowUp") (e.preventDefault(), setActive((current - 1 + items.length) % items.length));
            if (e.key === "Enter" && items[current]) onPick(items[current].to);
          }}
        />
        <ul>
          {items.map((it, i) => (
            <li key={it.to + it.label} aria-selected={i === current} onMouseEnter={() => setActive(i)} onClick={() => onPick(it.to)}>
              {it.label} {it.hint && <span className="muted">{it.hint}</span>}
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}
