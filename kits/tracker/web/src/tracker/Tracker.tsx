import { useCallback, useEffect, useState } from "react";
import { api } from "./api";
import { CatalogContext, type Catalog } from "./catalog";
import { CommandPalette } from "./CommandPalette";
import { Admin } from "./Admin";
import { Board } from "./Board";
import { Boards } from "./Boards";
import { invalidateFields } from "./fields";
import { useLive } from "./live";
import { go, href, onLinkClick, useRoute } from "./nav";
import { SignIn } from "./SignIn";
import { TaskDetail } from "./TaskDetail";
import { TaskList } from "./TaskList";
import "./tracker.css";

// Tracker is the whole signed-in app, mounted at /tracker.
export function Tracker() {
  const route = useRoute();
  const [catalog, setCatalog] = useState<Catalog | null | undefined>(undefined);
  const [error, setError] = useState("");
  const [palette, setPalette] = useState(false);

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

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPalette((open) => !open);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  if (error) return <p className="tracker" role="alert">{error}</p>;
  if (catalog === undefined) return <p className="tracker">Loading…</p>;
  if (catalog === null) return <SignIn onSignedIn={load} />;
  return (
    <CatalogContext.Provider value={catalog}>
      <div className="tracker" onClick={onLinkClick}>
        <header className="tracker-top">
          <a href={href({ name: "list" })} className="tracker-brand">Tracker</a>
          <button type="button" className="tracker-search" onClick={() => setPalette(true)}>
            Search or jump to… <kbd>Ctrl K</kbd>
          </button>
          <a href={href({ name: "boards" })}>Boards</a>
          {(catalog.me.admin || catalog.me.canCreateProjects) && <a href={href({ name: "admin" })}>Admin</a>}
          <span className="muted">{catalog.me.name || catalog.me.id}</span>
        </header>
        <main>
          {route.name === "list" && <TaskList />}
          {route.name === "task" && <TaskDetail key={route.key} taskKey={route.key} />}
          {route.name === "boards" && <Boards />}
          {route.name === "board" && <Board key={route.id} id={route.id} />}
          {route.name === "admin" && <Admin />}
        </main>
        {palette && (
          <CommandPalette
            onClose={() => setPalette(false)}
            onPick={(r) => {
              setPalette(false);
              go(r);
            }}
          />
        )}
      </div>
    </CatalogContext.Provider>
  );
}
