import { useEffect, useState } from "react";
import { api, type Person } from "./api";
import { remember } from "./people";

// PersonPicker searches people by name; "" is nobody.
export function PersonPicker({ value, label, onPick }: { value: string; label: string; onPick: (id: string) => void }) {
  const [q, setQ] = useState("");
  const [found, setFound] = useState<Person[]>([]);
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!open) return;
    let live = true;
    const timer = window.setTimeout(async () => {
      const people = await api.people(q);
      remember(people);
      if (live) setFound(people);
    }, 120);
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [q, open]);

  if (!open) {
    return (
      <button type="button" className="link" onClick={() => setOpen(true)}>
        {label || "Nobody"}
      </button>
    );
  }
  return (
    <span className="tracker-picker">
      <input autoFocus value={q} placeholder="Search people" onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => e.key === "Escape" && setOpen(false)} />
      <ul>
        {value && (
          <li>
            <button type="button" className="link" onClick={() => (onPick(""), setOpen(false))}>
              Nobody
            </button>
          </li>
        )}
        {found.map((p) => (
          <li key={p.id}>
            <button type="button" className="link" onClick={() => (onPick(p.id), setOpen(false))}>
              {p.name}
            </button>
          </li>
        ))}
      </ul>
    </span>
  );
}
