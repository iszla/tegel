import { useCallback, useEffect, useState } from "react";
import { api } from "./api";
import { CatalogContext, useCatalog, type Catalog } from "./catalog";
import { CommandPalette } from "./CommandPalette";
import { CreateTask, Shortcuts } from "./CreateTask";
import { Home } from "./Home";
import { UserSettings, meSectionName } from "./UserSettings";
import { Admin, adminSectionName, ProjectSettings, projectSectionName } from "./Settings";
import { Board } from "./Board";
import { Boards } from "./Boards";
import { invalidateFields } from "./fields";
import { useLive } from "./live";
import { closePeek, go, href, onLinkClick, pageKey, peeked, useRoute, type Route } from "./nav";
import { ExternalLink, X } from "lucide-react";
import { SignIn } from "./SignIn";
import { TaskDetail } from "./TaskDetail";
import { Inbox } from "./Inbox";
import { Planning } from "./Planning";
import { Roadmap } from "./Roadmap";
import { Week } from "./Week";
import { Reports } from "./Reports";
import { TaskList } from "./TaskList";
import { Shell } from "./Shell";
import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import "./tokens.css";
import "./ui.css";
import "./tracker.css";

// Tracker is the whole signed-in app, mounted at /tracker.
export function Tracker() {
  const route = useRoute();
  const [catalog, setCatalog] = useState<Catalog | null | undefined>(undefined);
  const [error, setError] = useState("");
  const [overlay, setOverlay] = useState<"" | "palette" | "create" | "shortcuts">("");
  const [newTitle, setNewTitle] = useState("");
  // Each navigation remounts the list, which reads its filters from the URL.
  // Opening or closing the task panel isn't a new visit.
  const [visit, setVisit] = useState(0);
  const [peek, setPeek] = useState(peeked);
  useEffect(() => {
    let page = pageKey();
    const on = () => {
      setPeek(peeked());
      if (pageKey() !== page) {
        page = pageKey();
        setVisit((v) => v + 1);
      }
    };
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);

  const load = useCallback(async () => {
    try {
      const me = await api.me();
      if (!me) return setCatalog(null);
      const [types, statuses, projects, sizes] = await Promise.all([api.types(), api.statuses(), api.projects(), api.sizes()]);
      setCatalog({ me, types, statuses, projects, sizes, reload: load });
    } catch (e) {
      setError((e as Error).message);
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  // Statuses or types changed somewhere: reload them.
  useLive(
    catalog ? ["statuses"] : [],
    (e) => (e.type === "fields.changed" ? invalidateFields() : void load()),
    () => (invalidateFields(), void load()),
  );

  // Global keys: Ctrl/Cmd+K, c, ?, and g then i/l/b. Single keys are
  // ignored while typing.
  useEffect(() => {
    let g = 0;
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setOverlay((o) => (o === "palette" ? "" : "palette"));
        return;
      }
      const t = e.target as HTMLElement;
      if (e.metaKey || e.ctrlKey || e.altKey || t.closest("input, textarea, select, [contenteditable], .overlay")) return;
      if (Date.now() - g < 1000) {
        g = 0;
        const to = {
          i: href({ name: "inbox" }),
          l: href({ name: "list" }),
          b: href({ name: "boards" }),
          h: href({ name: "home" }),
          p: href({ name: "planning" }),
          r: href({ name: "roadmap" }),
        }[e.key];
        if (to) go(to);
        return;
      }
      if (e.key === "g") g = Date.now();
      else if (e.key === "c") (e.preventDefault(), setNewTitle(""), setOverlay("create"));
      else if (e.key === "?") setOverlay("shortcuts");
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  if (error)
    return (
      <p className="t-app" role="alert">
        {error}
      </p>
    );
  if (catalog === undefined) return <p className="t-app">Loading…</p>;
  if (catalog === null) return <SignIn onSignedIn={load} />;
  return (
    <CatalogContext.Provider value={catalog}>
      <div onClick={onLinkClick}>
        <Shell route={route} crumbs={<Crumbs route={route} />} onSearch={() => setOverlay("palette")}>
          {route.name === "home" && <Home />}
          {route.name === "me" && <UserSettings section={route.section} />}
          {route.name === "list" && <TaskList key={visit} />}
          {route.name === "task" && <TaskDetail key={route.key} taskKey={route.key} />}
          {route.name === "boards" && <Boards />}
          {route.name === "board" && <Board key={route.id} id={route.id} />}
          {route.name === "admin" && <Admin section={route.section} />}
          {route.name === "settings" && <ProjectSettings key={route.key} projectKey={route.key} section={route.section} />}
          {route.name === "inbox" && <Inbox />}
          {route.name === "roadmap" && <Roadmap />}
          {route.name === "week" && <Week />}
          {route.name === "reports" && <Reports kind={route.kind} />}
          {route.name === "planning" && <Planning key={route.id ?? ""} id={route.id} />}
          {peek && (route.name === "list" || route.name === "board" || route.name === "planning" || route.name === "roadmap" || route.name === "week") && (
            <Peek taskKey={peek} />
          )}
          {overlay === "palette" && (
            <CommandPalette
              onClose={() => setOverlay("")}
              onPick={(r) => {
                setOverlay("");
                go(r);
              }}
              onCreate={(title) => {
                setNewTitle(title);
                setOverlay("create");
              }}
              onShortcuts={() => setOverlay("shortcuts")}
            />
          )}
          {overlay === "create" && <CreateTask initialTitle={newTitle} onClose={() => setOverlay("")} />}
          {overlay === "shortcuts" && <Shortcuts onClose={() => setOverlay("")} />}
        </Shell>
      </div>
    </CatalogContext.Provider>
  );
}

// Crumbs names where the user is, for the top bar.
function Crumbs({ route }: { route: Route }) {
  const { projects } = useCatalog();
  switch (route.name) {
    case "home":
      return <b>Home</b>;
    case "me":
      return (
        <>
          Your settings <span aria-hidden="true">/</span> <b>{meSectionName(route.section)}</b>
        </>
      );
    case "task":
      return (
        <>
          Tasks <span aria-hidden="true">/</span> <b>{route.key}</b>
        </>
      );
    case "boards":
      return <b>Boards</b>;
    case "board":
      return (
        <>
          <a href={href({ name: "boards" })}>Boards</a> <span aria-hidden="true">/</span> <b>Board</b>
        </>
      );
    case "admin":
      return (
        <>
          <a href={href({ name: "admin" })}>Admin</a> <span aria-hidden="true">/</span> <b>{adminSectionName(route.section) ?? "Settings"}</b>
        </>
      );
    case "settings":
      return (
        <>
          <a href={href({ name: "admin", section: "projects" })}>{route.key}</a> <span aria-hidden="true">/</span> <b>{projectSectionName(route.section)}</b>
        </>
      );
    case "inbox":
      return <b>Inbox</b>;
    case "planning":
      return <b>Planning</b>;
    case "week":
      return <b>My week</b>;
    case "reports":
      return (
        <>
          <a href={href({ name: "planning" })}>Planning</a> <span aria-hidden="true">/</span> <b>Reports</b>
        </>
      );
    case "roadmap":
      return (
        <>
          <a href={href({ name: "planning" })}>Planning</a> <span aria-hidden="true">/</span> <b>Roadmap</b>
        </>
      );
    default: {
      const id = new URLSearchParams(window.location.search).get("project");
      const p = projects.find((x) => x.id === id);
      return p ? (
        <>
          {p.name} <span aria-hidden="true">/</span> <b>Tasks</b>
        </>
      ) : (
        <b>All tasks</b>
      );
    }
  }
}

// Peek is the task panel over the list or board. Escape closes it.
function Peek({ taskKey }: { taskKey: string }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !(e.target as HTMLElement).closest("input, textarea, select, .menu")) closePeek();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  return (
    <div className="peek">
      <div className="scrim peek-scrim" onClick={closePeek} />
      <aside className="panel" aria-label={`Task ${taskKey}`}>
        <div className="panel-top">
          <span className="key">{taskKey}</span>
          <div className="actions">
            <a href={href({ name: "task", key: taskKey })} className="btn btn-ghost btn-icon" aria-label="Open as full page" title="Open as full page">
              <ExternalLink className="ic" />
            </a>
            <button type="button" className="btn btn-ghost btn-icon" aria-label="Close" title="Close (Esc)" onClick={closePeek}>
              <X className="ic" />
            </button>
          </div>
        </div>
        <div className="panel-body">
          <TaskDetail key={taskKey} taskKey={taskKey} mode="panel" />
        </div>
      </aside>
    </div>
  );
}
