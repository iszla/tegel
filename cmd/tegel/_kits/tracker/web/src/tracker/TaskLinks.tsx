import { useCallback, useEffect, useState } from "react";
import { api, leaf, type LinkKind, type Task } from "./api";
import { Link2, X } from "lucide-react";
import { href } from "./nav";
import { statusIcon } from "./Status";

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
    <>
      <div className="block-head">
        <h3>Links</h3>
        <span className="n">
          {links.length}
          {hidden > 0 && `, and ${hidden} you can't see`}
        </span>
      </div>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      {links.length > 0 && (
        <div className="list">
          {links.map((l) => (
            <div key={l.kind + l.task.id} className="row">
              <span className="label" style={{ width: 110 }}>
                {kindName(l.kind)}
              </span>
              <span className={`st ${statusIcon(l.task.category)}`} />
              <a className="key" href={href({ name: "task", key: l.task.key })}>
                {l.task.key}
              </a>
              <span className="title">{l.task.title}</span>
              {editable && (
                <button
                  type="button"
                  className="btn btn-ghost btn-icon"
                  aria-label={`Remove link to ${l.task.key}`}
                  onClick={() => run(() => api.unlink(task.id, l.kind, l.task.id))}
                >
                  <X className="ic" />
                </button>
              )}
            </div>
          ))}
        </div>
      )}
      {editable && (
        <form
          className="quick"
          style={{ marginTop: 8 }}
          onSubmit={async (e) => {
            e.preventDefault();
            const form = e.currentTarget;
            const other = String(new FormData(form).get("other")).trim();
            if (other && (await run(() => api.link(task.id, kind, other)))) form.reset();
          }}
        >
          <Link2 className="ic" />
          <select className="chip" value={kind} onChange={(e) => setKind(e.target.value as LinkKind)} aria-label="Link kind">
            {kinds.map((k) => (
              <option key={k.id} value={k.id}>
                {k.name}
              </option>
            ))}
          </select>
          <input className="input" name="other" placeholder="Key, e.g. BE-12, then Enter" required aria-label="Other task" />
        </form>
      )}
    </>
  );
}
