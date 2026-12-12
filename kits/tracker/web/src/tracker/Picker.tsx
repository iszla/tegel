import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { t } from "@lingui/core/macro";
import { Trans } from "@lingui/react/macro";
import { api } from "./api";
import { Avatar } from "./bits";
import { remember } from "./people";

export type Choice = { id: string; label: string; icon?: ReactNode; hint?: string };

// Picker is a small menu that filters as you type: arrows move, Enter
// picks, Escape closes. It opens below its trigger (put both in a
// position: relative wrapper) or above it with up.
export function Picker({
  choices,
  onPick,
  onClose,
  placeholder = "Filter",
  up,
  load,
}: {
  choices: Choice[];
  onPick: (id: string) => void;
  onClose: () => void;
  placeholder?: string;
  up?: boolean;
  load?: (q: string) => Promise<Choice[]>;
}) {
  const [q, setQ] = useState("");
  const [loaded, setLoaded] = useState<Choice[]>([]);
  const [at, setAt] = useState(0);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!load) return;
    let live = true;
    const x = window.setTimeout(() => void load(q).then((c) => live && setLoaded(c)), 120);
    return () => {
      live = false;
      window.clearTimeout(x);
    };
  }, [q, load]);
  useEffect(() => {
    const away = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && onClose();
    document.addEventListener("mousedown", away);
    return () => document.removeEventListener("mousedown", away);
  }, [onClose]);
  const shown = useMemo(() => {
    const all = [...choices, ...loaded.filter((l) => !choices.some((c) => c.id === l.id))];
    const n = q.trim().toLowerCase();
    return n && !load ? all.filter((c) => c.label.toLowerCase().includes(n)) : all;
  }, [choices, loaded, q, load]);
  useEffect(() => setAt(0), [q]);

  return (
    <div className={up ? "menu up" : "menu"} ref={box} role="dialog">
      <input
        autoFocus
        className="menu-input"
        value={q}
        placeholder={placeholder}
        aria-label={placeholder}
        onChange={(e) => setQ(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Escape") (e.stopPropagation(), onClose());
          else if (e.key === "ArrowDown") (e.preventDefault(), setAt((i) => Math.min(i + 1, shown.length - 1)));
          else if (e.key === "ArrowUp") (e.preventDefault(), setAt((i) => Math.max(i - 1, 0)));
          else if (e.key === "Enter" && shown[at]) (e.preventDefault(), onPick(shown[at].id));
        }}
      />
      <ul role="listbox">
        {shown.map((c, i) => (
          <li
            key={c.id}
            role="option"
            aria-selected={i === at}
            className={i === at ? "on" : ""}
            onMouseEnter={() => setAt(i)}
            onMouseDown={(e) => (e.preventDefault(), onPick(c.id))}
          >
            {c.icon}
            <span className="menu-label">{c.label}</span>
            {c.hint && <span className="kbd">{c.hint}</span>}
          </li>
        ))}
        {shown.length === 0 && (
          <li className="muted">
            <Trans>Nothing matches</Trans>
          </li>
        )}
      </ul>
    </div>
  );
}

// loadPeople searches people for a Picker, with "Nobody" first.
export async function loadPeople(q: string): Promise<Choice[]> {
  const people = await api.people(q);
  remember(people);
  return [{ id: "", label: t`Nobody`, icon: <Avatar id="" /> }, ...people.map((p) => ({ id: p.id, label: p.name, icon: <Avatar id={p.id} name={p.name} /> }))];
}
