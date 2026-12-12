import { useEffect, useState } from "react";
import { api, type SavedView } from "./api";

const listeners = new Set<() => void>();

// viewsChanged tells the menu to fetch the saved views again.
export const viewsChanged = () => listeners.forEach((l) => l());

export function useViews(): SavedView[] {
  const [views, setViews] = useState<SavedView[]>([]);
  useEffect(() => {
    const load = () => void api.views().then(setViews, () => undefined);
    load();
    listeners.add(load);
    return () => void listeners.delete(load);
  }, []);
  return views;
}
