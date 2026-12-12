import { tenantPrefix } from "../workspace";

// The tracker's pages are in the workspace, under BASE. They are plain
// paths, so links can be opened in new tabs and shared.
const BASE = `${tenantPrefix()}/app/tracker`;

export type Route =
  | { name: "list" }
  | { name: "task"; key: string }
  | { name: "boards" }
  | { name: "board"; id: string }
  | { name: "settings"; key: string; section?: string }
  | { name: "planning"; id?: string }
  | { name: "roadmap" }
  | { name: "week" }
  | { name: "reports"; kind?: string };

export function href(r: Route): string {
  switch (r.name) {
    case "list":
      return `${BASE}/tasks`;
    case "task":
      return `${BASE}/tasks/${encodeURIComponent(r.key)}`;
    case "board":
      return `${BASE}/boards/${encodeURIComponent(r.id)}`;
    case "settings":
      return `${BASE}/projects/${encodeURIComponent(r.key)}/settings${r.section ? `/${r.section}` : ""}`;
    case "reports":
      return `${BASE}/reports${r.kind ? `/${r.kind}` : ""}`;
    case "planning":
      return `${BASE}/planning${r.id ? `/${encodeURIComponent(r.id)}` : ""}`;
    default:
      return `${BASE}/${r.name}`;
  }
}

export function go(r: Route | string) {
  const url = typeof r === "string" ? r : href(r);
  if (url === window.location.pathname + window.location.search) return;
  window.history.pushState(null, "", url);
  window.dispatchEvent(new PopStateEvent("popstate"));
}

// A task "peeked" opens in the panel over the list or board, keeping the
// page under it; its key is in the URL (?task=BE-12), so it can be shared.
export function peekHref(key: string): string {
  const s = new URLSearchParams(window.location.search);
  s.set("task", key);
  return `${window.location.pathname}?${s}`;
}

// openTask shows a task in the panel where the page has one, else on its
// own page.
export function openTask(key: string) {
  const page = window.location.pathname.slice(BASE.length);
  const peeks = window.location.pathname.startsWith(BASE) && /^\/(tasks|boards\/[^/]+|planning(\/[^/]+)?|roadmap|week)$/.test(page);
  go(peeks ? peekHref(key) : href({ name: "task", key }));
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
