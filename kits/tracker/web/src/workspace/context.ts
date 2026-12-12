import { createContext, useContext, useEffect } from "react";
import type { Area } from "./area";
import type { Me } from "./api";

// Crumb is the name of a page below another one: a menu item, or under at
// path.
export type Crumb = { name: string; under?: string; path?: string };

export type WorkspaceValue = {
  me: Me;
  areas: Area[];
  // can tells whether to show something; the server decides again.
  can: (perm?: string) => boolean;
  // setCrumb names the page in the top bar; use useCrumb.
  setCrumb: (crumb: Crumb) => void;
  // reload fetches me again, after settings changed.
  reload: () => Promise<void>;
};

export const WorkspaceContext = createContext<WorkspaceValue | null>(null);

export function useWorkspace(): WorkspaceValue {
  const w = useContext(WorkspaceContext);
  if (!w) throw new Error("useWorkspace outside <Workspace>");
  return w;
}

// useCrumb names a page below a menu item, "Brf Tallbacken" under
// Customers, in the top bar and the browser's tab. under and path are for a
// page that isn't below a menu item.
export function useCrumb(name: string, under?: string, path?: string) {
  const { setCrumb } = useWorkspace();
  useEffect(() => {
    setCrumb({ name, under, path });
    return () => setCrumb({ name: "" });
  }, [name, under, path, setCrumb]);
}

export type Toast = (text: string, undo?: () => void) => void;
export const ToastContext = createContext<Toast>(() => undefined);
// useToast shows a short message, with an Undo button when given one.
export const useToast = () => useContext(ToastContext);
