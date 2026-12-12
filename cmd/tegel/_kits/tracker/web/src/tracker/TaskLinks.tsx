import { useCallback, useEffect, useState } from "react";
import type { MessageDescriptor } from "@lingui/core";
import { msg } from "@lingui/core/macro";
import { Trans, useLingui } from "@lingui/react/macro";
import { api, leaf, type LinkKind, type RemoteLink, type Task } from "./api";
import { ExternalLink, Link2, X } from "lucide-react";
import { href } from "./nav";
import { statusIcon } from "./Status";

const kinds: { id: LinkKind; name: MessageDescriptor }[] = [
  { id: "blocks", name: msg`blocks` },
  { id: "blocked_by", name: msg`is blocked by` },
  { id: "relates", name: msg`relates to` },
  { id: "duplicates", name: msg`duplicates` },
  { id: "duplicated_by", name: msg`is duplicated by` },
];
// kindName is what a link of kind k says about the task: "is blocked by".
export const kindName = (k: string) => kinds.find((x) => x.id === k)?.name;

// TaskLinks lists a task's links and adds or removes them. version reloads
// them when the task changes.
export function TaskLinks({ task, editable }: { task: Task; editable: boolean }) {
  const { t } = useLingui();
  const [links, setLinks] = useState<{ kind: LinkKind; task: Task }[]>([]);
  const [hidden, setHidden] = useState(0);
  const [error, setError] = useState("");
  const [kind, setKind] = useState<LinkKind>("blocks");

  const load = useCallback(async () => {
    try {
      const l = await api.links(task.id);
      const ids = (l.links ?? []).map((x) => x.taskId);
      const found = ids.length ? await api.query({ filter: leaf("id", ...ids), archived: true }) : [];
      const byId = new Map(found.map((x) => [x.id, x]));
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
        <h3>
          <Trans>Links</Trans>
        </h3>
        <span className="n">
          {links.length}
          {hidden > 0 && <Trans>, and {hidden} you can't see</Trans>}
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
                {t(kindName(l.kind)!)}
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
                  aria-label={t`Remove link to ${l.task.key}`}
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
          <select className="chip" value={kind} onChange={(e) => setKind(e.target.value as LinkKind)} aria-label={t`Link kind`}>
            {kinds.map((k) => (
              <option key={k.id} value={k.id}>
                {t(k.name)}
              </option>
            ))}
          </select>
          <input className="input" name="other" placeholder={t`Key, such as BE-12, then Enter`} required aria-label={t`Other task`} />
        </form>
      )}
    </>
  );
}

const tone: Record<string, string> = { good: "ok", bad: "bad", warning: "warn" };

// RemoteLinks lists things outside the tracker linked to the task, such as
// pull requests an app keeps up to date, and adds your own.
export function RemoteLinks({ task, editable }: { task: Task; editable: boolean }) {
  const { t } = useLingui();
  const [links, setLinks] = useState<RemoteLink[]>([]);
  const [adding, setAdding] = useState(false);
  const [error, setError] = useState("");
  const load = useCallback(async () => {
    try {
      setLinks(await api.remoteLinks(task.id));
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, [task.id]);
  // Every live event about the task refetches it (a new object), and
  // apps' link changes come as such events without a new version.
  useEffect(() => {
    void load();
  }, [load, task]);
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

  if (!editable && links.length === 0) return null;
  return (
    <>
      <div className="block-head">
        <h3>
          <Trans>Elsewhere</Trans>
        </h3>
        <span className="n">{links.length}</span>
        {editable && !adding && (
          <button type="button" className="btn btn-ghost" style={{ marginLeft: "auto" }} onClick={() => setAdding(true)}>
            <ExternalLink className="ic" />
            <Trans>Add a web link</Trans>
          </button>
        )}
      </div>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      {links.map((l) => (
        <div key={l.id} className="remote">
          <ExternalLink className="ic" aria-hidden="true" />
          <a href={l.url} target="_blank" rel="noopener noreferrer">
            {l.title}
          </a>
          {l.status && <span className={`badge ${tone[l.tone ?? ""] ?? ""}`}>{l.status}</span>}
          <span className="muted" style={{ fontSize: 12 }}>
            {l.ownerName || l.owner.replace(/^(user|app):/, "")}
          </span>
          {editable && (
            <button type="button" className="tag-x" aria-label={t`Remove ${l.title}`} onClick={() => run(() => api.deleteRemoteLink(l.id))}>
              <X className="ic" />
            </button>
          )}
        </div>
      ))}
      {adding && (
        <form
          className="quick"
          style={{ marginTop: 8 }}
          onSubmit={async (e) => {
            e.preventDefault();
            const f = new FormData(e.currentTarget);
            if (await run(() => api.setRemoteLink(task.id, { url: String(f.get("url")).trim(), title: String(f.get("title")).trim() }))) setAdding(false);
          }}
        >
          <input className="input" name="url" type="url" required placeholder={t`https://…`} aria-label={t`Link URL`} autoFocus />
          <input className="input" name="title" required placeholder={t`Title, such as Design`} aria-label={t`Link title`} />
          <button type="submit" className="btn">
            <Trans>Add</Trans>
          </button>
          <button type="button" className="btn btn-ghost" onClick={() => setAdding(false)}>
            <Trans>Cancel</Trans>
          </button>
        </form>
      )}
    </>
  );
}
