import { useCallback, useEffect, useState } from "react";
import { api, leaf, type LinkKind, type Task } from "./api";
import { href } from "./nav";

const kinds: { id: LinkKind; name: string }[] = [
  { id: "blocks", name: "blocks" },
  { id: "blocked_by", name: "is blocked by" },
  { id: "relates", name: "relates to" },
  { id: "duplicates", name: "duplicates" },
  { id: "duplicated_by", name: "is duplicated by" },
];
const kindName = (k: LinkKind) => kinds.find((x) => x.id === k)?.name ?? k;

// TaskLinks lists a task's links and adds or removes them. version reloads
// them when the task changes.
export function TaskLinks({ task, editable }: { task: Task; editable: boolean }) {
  const [links, setLinks] = useState<{ kind: LinkKind; task: Task }[]>([]);
  const [hidden, setHidden] = useState(0);
  const [error, setError] = useState("");
  const [kind, setKind] = useState<LinkKind>("blocks");

  const load = useCallback(async () => {
    try {
      const l = await api.links(task.id);
      const ids = (l.links ?? []).map((x) => x.taskId);
      const found = ids.length ? await api.query({ filter: leaf("id", ...ids), archived: true }) : [];
      const byId = new Map(found.map((t) => [t.id, t]));
      setLinks((l.links ?? []).flatMap((x) => (byId.has(x.taskId) ? [{ kind: x.kind, task: byId.get(x.taskId)! }] : [])));
      setHidden(l.hidden);
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, [task.id]);
  useEffect(() => {
    void load();
  }, [load, task.version]);

  const run = async (fn: () => Promise<unknown>) => {
    try {
      await fn();
      await load();
      return true;
    } catch (e) {
      setError((e as Error).message);
      return false;
    }
  };

  if (!editable && links.length === 0 && hidden === 0) return null;
  return (
    <section>
      <h2>Links</h2>
      {error && <p role="alert">{error}</p>}
      <ul className="tracker-children">
        {links.map((l) => (
          <li key={l.kind + l.task.id}>
            <span className="muted">{kindName(l.kind)}</span> <a href={href({ name: "task", key: l.task.key })}>{l.task.key}</a> {l.task.title}
            {l.task.category === "done" && <span className="muted"> · done</span>}{" "}
            {editable && (
              <button type="button" className="link danger" onClick={() => run(() => api.unlink(task.id, l.kind, l.task.id))}>
                Remove
              </button>
            )}
          </li>
        ))}
        {hidden > 0 && <li className="muted">{hidden} more to tasks you can't see</li>}
      </ul>
      {editable && (
        <form
          className="tracker-quick"
          onSubmit={async (e) => {
            e.preventDefault();
            const form = e.currentTarget;
            const other = String(new FormData(form).get("other")).trim();
            if (other && (await run(() => api.link(task.id, kind, other)))) form.reset();
          }}
        >
          <select value={kind} onChange={(e) => setKind(e.target.value as LinkKind)} aria-label="Link kind">
            {kinds.map((k) => (
              <option key={k.id} value={k.id}>
                This task {k.name}
              </option>
            ))}
          </select>
          <input name="other" placeholder="Key, e.g. BE-12" required aria-label="Other task" />
          <button type="submit">Link</button>
        </form>
      )}
    </section>
  );
}
