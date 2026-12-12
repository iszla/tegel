import type * as React from "react";
import { useMemo, useSyncExternalStore } from "react";

// The workspace runs at /app, or at /<tenant>/app in tenant path mode,
// where every call must carry the same prefix.
const appPath = /^(\/[^/]+)?\/app(\/|$)/;

// tenantPrefix is the path before /app: "/acme" in tenant path mode, ""
// otherwise.
export function tenantPrefix(pathname = window.location.pathname): string {
  return appPath.exec(pathname)?.[1] ?? "";
}

const BASE = tenantPrefix() + "/app";

// link is the address of a page in the workspace: link("customers/cus_1").
// Pages are plain paths, so they can be shared and opened in new tabs.
export const link = (path: string) => (path ? `${BASE}/${path}` : BASE);

// go opens a page without reloading.
export function go(path: string, { replace = false } = {}) {
  const url = link(path);
  if (url === window.location.pathname + window.location.search) return;
  if (replace) window.history.replaceState(null, "", url);
  else window.history.pushState(null, "", url);
  window.dispatchEvent(new PopStateEvent("popstate"));
}

const subscribe = (changed: () => void) => {
  window.addEventListener("popstate", changed);
  return () => window.removeEventListener("popstate", changed);
};

// usePath is the current page inside the workspace, without its query:
// "customers/cus_1", or "" for the first one.
export function usePath(): string {
  const at = useSyncExternalStore(subscribe, () => window.location.pathname);
  return at.slice(BASE.length).replace(/^\/+|\/+$/g, "");
}

// useQuery is what the page's address says after the ?, such as a list's
// filters, so a filtered list can be shared and Back works. set changes
// some of it; an empty value is left out.
export function useQuery(): [URLSearchParams, (change: Record<string, string>) => void] {
  const search = useSyncExternalStore(subscribe, () => window.location.search);
  const set = (change: Record<string, string>) => {
    const q = new URLSearchParams(window.location.search);
    for (const [k, v] of Object.entries(change)) {
      if (v) q.set(k, v);
      else q.delete(k);
    }
    const path = window.location.pathname.slice(BASE.length + 1);
    go(q.size ? `${path}?${q}` : path, { replace: true });
  };
  return [useMemo(() => new URLSearchParams(search), [search]), set];
}

// match compares a page's pattern, "customers/:id", with a path. It returns
// the parts with names, or null.
export function match(pattern: string, path: string): Record<string, string> | null {
  const want = pattern.split("/");
  const have = path.split("/");
  if (want.length !== have.length) return null;
  const params: Record<string, string> = {};
  for (const [i, part] of want.entries()) {
    if (part.startsWith(":")) params[part.slice(1)] = decodeURIComponent(have[i]);
    else if (part !== have[i]) return null;
  }
  return params;
}

// onLinkClick opens links to the workspace without reloading.
export function onLinkClick(e: React.MouseEvent) {
  if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  const a = (e.target as HTMLElement).closest("a");
  if (!a || a.target || a.download || a.origin !== window.location.origin) return;
  if (a.pathname !== BASE && !a.pathname.startsWith(BASE + "/")) return;
  e.preventDefault();
  go(a.pathname.slice(BASE.length + 1) + a.search);
}

// opensRow makes a whole table row a target for the mouse: a click anywhere
// in it follows the row's own link (.row-link), which is what the keyboard
// and screen readers use. Links, buttons and fields in the row, and marking
// text, work as usual.
export const opensRow = {
  className: "click",
  onClick: (e: React.MouseEvent<HTMLTableRowElement>) => {
    if ((e.target as HTMLElement).closest("a, button, input, select, label") || window.getSelection()?.toString()) return;
    const { ctrlKey, metaKey, shiftKey } = e;
    e.currentTarget.querySelector(".row-link")?.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, ctrlKey, metaKey, shiftKey }));
  },
};
