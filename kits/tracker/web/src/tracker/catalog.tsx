import { createContext, useContext, useEffect, useMemo, useSyncExternalStore, type ReactNode } from "react";
import { Failure, useWorkspace } from "../workspace";
import { api, type Project, type Size, type Status, type TaskType } from "./api";
import "@fontsource-variable/jetbrains-mono";
import "./tokens.css";
import "./ui.css";

type Lists = { types: TaskType[]; statuses: Status[]; projects: Project[]; sizes: Size[] };

// Catalog is what every screen needs to label tasks, and what the reader
// may do.
export type Catalog = Lists & {
  me: { id: string; name: string; admin: boolean; canCreateProjects: boolean };
  reload: () => Promise<void>;
};

// The lists are kept here, not in a component, because each page, part of
// the first page and settings section of the tracker is its own tree.
let state: { lists?: Lists; error?: string } = {};
let loading = false;
const listeners = new Set<() => void>();

export async function reloadCatalog(): Promise<void> {
  loading = true;
  try {
    const [types, statuses, projects, sizes] = await Promise.all([api.types(), api.statuses(), api.projects(), api.sizes()]);
    state = { lists: { types, statuses, projects, sizes } };
  } catch (e) {
    state = { ...state, error: (e as Error).message };
  }
  loading = false;
  listeners.forEach((l) => l());
}

function subscribe(l: () => void) {
  listeners.add(l);
  return () => void listeners.delete(l);
}

// useLists is the lists, or undefined until they are there.
export function useLists() {
  const s = useSyncExternalStore(subscribe, () => state);
  useEffect(() => {
    if (!state.lists && !loading) void reloadCatalog();
  }, []);
  return s;
}

const CatalogContext = createContext<Catalog | null>(null);

// Tracker is around everything the kit shows in the workspace: it loads the
// catalog and brings the kit's own styles.
export function Tracker({ children }: { children: ReactNode }) {
  const { me, can } = useWorkspace();
  const { lists, error } = useLists();
  const catalog = useMemo(
    () => lists && { ...lists, reload: reloadCatalog, me: { id: me.id, name: me.name, admin: can("tracker.admin"), canCreateProjects: can("tracker.project.create") } },
    [lists, me, can],
  );
  if (!catalog) return error ? <Failure>{error}</Failure> : null;
  return (
    <CatalogContext.Provider value={catalog}>
      <div className="t-app own-styles">{children}</div>
    </CatalogContext.Provider>
  );
}

export function useCatalog(): Catalog {
  const c = useContext(CatalogContext);
  if (!c) throw new Error("useCatalog outside <Tracker>");
  return c;
}

export const byId = <T extends { id: string }>(list: T[]) => new Map(list.map((x) => [x.id, x]));
