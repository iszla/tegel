import { useEffect, useState, useSyncExternalStore } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { Bookmark, Timer, Users, X } from "lucide-react";
import { useEvents, useWorkspace } from "../workspace";
import { api, type Board, type SavedView } from "./api";
import { reloadCatalog, useLists } from "./catalog";
import { projectColour } from "./colours";
import { invalidateFields } from "./fields";
import { href } from "./nav";
import { useViews, viewsChanged } from "./views";

const subscribe = (changed: () => void) => {
  window.addEventListener("popstate", changed);
  return () => window.removeEventListener("popstate", changed);
};

// Side is the tracker's part of the menu below its pages: the projects,
// with their boards and views, and the other saved views. The menu is
// always there, so this is also where changes of the catalog are heard.
export function Side() {
  const { can } = useWorkspace();
  return can("tracker.task.view") ? <Projects /> : null;
}

function Projects() {
  const { t } = useLingui();
  const { me, can } = useWorkspace();
  const { lists } = useLists();
  const views = useViews();
  const [boards, setBoards] = useState<Board[]>([]);
  const here = useSyncExternalStore(subscribe, () => window.location.pathname + window.location.search);
  const reload = () => {
    invalidateFields();
    void reloadCatalog();
  };
  useEvents(["statuses"], (e) => (e.type === "fields.changed" ? invalidateFields() : void reloadCatalog()), reload);
  useEffect(() => {
    api.boards().then(setBoards, () => undefined);
  }, [lists]);
  if (!lists) return null;
  const at = new URL(here, window.location.origin);
  const project = at.pathname === href({ name: "list" }) ? at.searchParams.get("project") : null;
  const viewHref = (v: SavedView) => `${href({ name: "list" })}${v.query ? `?${v.query}` : ""}`;
  const item = (url: string, on = here === url) => ({ href: url, className: on ? "side-item on" : "side-item", "aria-current": on ? ("page" as const) : undefined });
  const others = views.filter((v) => v.scope !== "project");
  return (
    <div className="t-side">
      {lists.projects.some((p) => p.worklogs) && (
        <a {...item(href({ name: "week" }), at.pathname === href({ name: "week" }))}>
          <Timer className="ic" />
          <Trans>My week</Trans>
        </a>
      )}
      {lists.projects.length > 0 && (
        <div className="side-head">
          <Trans>Projects</Trans>
        </div>
      )}
      {lists.projects.map((p) => (
        <div key={p.id} className="t-project">
          <a {...item(`${href({ name: "list" })}?project=${encodeURIComponent(p.id)}`, project === p.id)}>
            <span className="t-proj" style={{ background: projectColour(p.id) }}>
              {p.key.slice(0, 2)}
            </span>
            <span className="side-name">{p.name}</span>
          </a>
          <div className="t-sub">
            {boards
              .filter((b) => b.projectId === p.id)
              .slice(0, 1)
              .map((b) => (
                <a key={b.id} {...item(href({ name: "board", id: b.id }), at.pathname === href({ name: "board", id: b.id }))}>
                  <Trans>Board</Trans>
                </a>
              ))}
            {views
              .filter((v) => v.scope === "project" && v.projectId === p.id)
              .map((v) => (
                <a key={v.id} {...item(viewHref(v))}>
                  <span className="side-name">{v.name}</span>
                </a>
              ))}
          </div>
        </div>
      ))}
      {others.length > 0 && (
        <div className="side-head">
          <Trans>Saved views</Trans>
        </div>
      )}
      {others.map((v) => (
        <span key={v.id} className="t-view">
          <a {...item(viewHref(v))} title={v.scope === "tenant" ? t`Shared with everyone` : t`Only you`}>
            {v.scope === "tenant" ? <Users className="ic" /> : <Bookmark className="ic" />}
            <span className="side-name">{v.name}</span>
          </a>
          {(v.owner === me.id || can("tracker.admin")) && (
            <button
              type="button"
              className="btn btn-icon btn-ghost"
              aria-label={t`Delete the view ${v.name}`}
              onClick={async () => {
                if (!window.confirm(v.scope === "tenant" ? t`Delete the view “${v.name}” for everyone?` : t`Delete the view “${v.name}”?`)) return;
                await api.deleteView(v.id).catch(() => undefined);
                viewsChanged();
              }}
            >
              <X className="ic" />
            </button>
          )}
        </span>
      ))}
    </div>
  );
}
