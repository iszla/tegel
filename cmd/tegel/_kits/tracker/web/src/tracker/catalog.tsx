import { createContext, useContext } from "react";
import type { Me, Project, Size, Status, TaskType } from "./api";

// Catalog is what every screen needs to label tasks, loaded once.
export type Catalog = {
  me: Me;
  types: TaskType[];
  statuses: Status[];
  projects: Project[];
  sizes: Size[];
  reload: () => Promise<void>;
};

export const CatalogContext = createContext<Catalog | null>(null);

export function useCatalog(): Catalog {
  const c = useContext(CatalogContext);
  if (!c) throw new Error("useCatalog outside <Tracker>");
  return c;
}

export const byId = <T extends { id: string }>(list: T[]) => new Map(list.map((x) => [x.id, x]));
