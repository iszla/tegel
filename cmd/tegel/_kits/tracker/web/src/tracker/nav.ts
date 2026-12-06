import { useEffect, useState } from "react";

// The tracker runs at /tracker, or at /<tenant>/tracker in tenant path
// mode, where every call (API, uploads, sign-in, the event stream) must
// carry the same prefix.
const appPath = /^(\/[^/]+)?\/tracker(\/|$)/;

// tenantPrefix is the path before /tracker: "/acme" in tenant path mode,
// "" otherwise.
export function tenantPrefix(pathname = window.location.pathname): string {
  return appPath.exec(pathname)?.[1] ?? "";
}

// The tracker lives under BASE; routes are plain paths, so links can be
// opened in new tabs and shared.
export const BASE = tenantPrefix() + "/tracker";

export type Route =
  | { name: "home" }
  | { name: "list" }
  | { name: "me"; section?: string }
  | { name: "task"; key: string }
  | { name: "boards" }
  | { name: "board"; id: string }
  | { name: "admin"; section?: string }
  | { name: "settings"; key: string; section?: string }
  | { name: "inbox" }
  | { name: "planning"; id?: string }
  | { name: "roadmap" }
  | { name: "week" }
  | { name: "reports"; kind?: string };

export function parse(path: string): Route {
  const rest = path.slice(BASE.length).replace(/\/+$/, "");
  const task = rest.match(/^\/tasks\/([^/]+)$/);
  if (task) return { name: "task", key: decodeURIComponent(task[1]).toUpperCase() };
  const board = rest.match(/^\/boards\/([^/]+)$/);
  if (board) return { name: "board", id: decodeURIComponent(board[1]) };
  if (rest === "/boards") return { name: "boards" };
  const admin = rest.match(/^\/admin(?:\/([a-z-]+))?$/);
  if (admin) return { name: "admin", section: admin[1] };
  const settings = rest.match(/^\/projects\/([^/]+)\/settings(?:\/([a-z-]+))?$/);
  if (settings) return { name: "settings", key: decodeURIComponent(settings[1]).toUpperCase(), section: settings[2] };
  if (rest === "/inbox") return { name: "inbox" };
  if (rest === "/tasks") return { name: "list" };
  const me = rest.match(/^\/me(?:\/([a-z-]+))?$/);
  if (me) return { name: "me", section: me[1] };
  if (rest === "/roadmap") return { name: "roadmap" };
  if (rest === "/week") return { name: "week" };
  const reports = rest.match(/^\/reports(?:\/([a-z]+))?$/);
  if (reports) return { name: "reports", kind: reports[1] };
  const planning = rest.match(/^\/planning(?:\/([^/]+))?$/);
  if (planning) return { name: "planning", id: planning[1] && decodeURIComponent(planning[1]) };
  // Before Home, the list was at the base: keep its filtered links working.
  return rest === "" && !window.location.search ? { name: "home" } : { name: "list" };
}

export function href(r: Route): string {
  switch (r.name) {
    case "task":
      return `${BASE}/tasks/${encodeURIComponent(r.key)}`;
    case "boards":
      return `${BASE}/boards`;
    case "board":
      return `${BASE}/boards/${encodeURIComponent(r.id)}`;
    case "admin":
      return `${BASE}/admin${r.section ? `/${r.section}` : ""}`;
    case "settings":
      return `${BASE}/projects/${encodeURIComponent(r.key)}/settings${r.section ? `/${r.section}` : ""}`;
    case "inbox":
      return `${BASE}/inbox`;
    case "list":
      return `${BASE}/tasks`;
    case "me":
      return `${BASE}/me${r.section ? `/${r.section}` : ""}`;
    case "roadmap":
      return `${BASE}/roadmap`;
    case "week":
      return `${BASE}/week`;
    case "reports":
      return `${BASE}/reports${r.kind ? `/${r.kind}` : ""}`;
    case "planning":
      return `${BASE}/planning${r.id ? `/${encodeURIComponent(r.id)}` : ""}`;
    default:
      return BASE;
  }
}

export function go(r: Route | string) {
  const url = typeof r === "string" ? r : href(r);
  if (url === window.location.pathname + window.location.search) return;
  window.history.pushState(null, "", url);
  window.dispatchEvent(new PopStateEvent("popstate"));
}

export function useRoute(): Route {
  const [route, setRoute] = useState(() => parse(window.location.pathname));
  useEffect(() => {
    const on = () => setRoute(parse(window.location.pathname));
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, []);
  return route;
}

// onLinkClick routes clicks on same-origin tracker links in the page
// (including links inside rendered descriptions) without a reload.
export function onLinkClick(e: React.MouseEvent) {
  if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  const a = (e.target as HTMLElement).closest("a");
  if (!a || a.target || a.origin !== window.location.origin || !a.pathname.startsWith(BASE)) return;
  e.preventDefault();
  go(a.pathname + a.search);
}

// A task "peeked" opens in the panel over the list or board, keeping the
// page under it; its key is in the URL (?task=BE-12), so it can be shared.
export function peekHref(key: string): string {
  const s = new URLSearchParams(window.location.search);
  s.set("task", key);
  return `${window.location.pathname}?${s}`;
}

export function closePeek() {
  const s = new URLSearchParams(window.location.search);
  s.delete("task");
  const qs = s.toString();
  go(window.location.pathname + (qs ? `?${qs}` : ""));
}

export function peeked(): string {
  return new URLSearchParams(window.location.search).get("task")?.toUpperCase() ?? "";
}

// pageKey is the URL without the peeked task: a change in it is a new page.
export function pageKey(): string {
  const s = new URLSearchParams(window.location.search);
  s.delete("task");
  return window.location.pathname + "?" + s;
}
