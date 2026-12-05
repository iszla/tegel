import type { Task } from "./api";

// Progress is a bar of done descendants, with hidden ones counted apart.
export function Progress({ task }: { task: Task }) {
  const p = task.progress;
  if (p.total === 0 && p.hidden === 0) return null;
  const pct = p.total ? Math.round((p.done / p.total) * 100) : 0;
  const label = `${p.done} of ${p.total} done` + (p.points ? `, ${p.donePoints} of ${p.points} points` : "") + (p.hidden ? `, ${p.hidden} more you can't see` : "");
  return (
    <span className="tracker-progress" title={label}>
      <span className="bar">
        <span style={{ width: `${pct}%` }} />
      </span>
      <span className="muted">
        {p.done}/{p.total}
        {p.hidden > 0 && ` +${p.hidden}`}
      </span>
    </span>
  );
}
