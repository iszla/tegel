import type { Component } from "svelte";
import { Router, type Route } from "../tegel/ui/router.svelte";

// The workspace runs at /app, or at /<tenant>/app in tenant path mode,
// where every call must carry the same prefix.
const appPath = /^(\/[^/]+)?\/app(\/|$)/;

/** The path before /app: "/acme" in tenant path mode, "" otherwise. */
export function tenantPrefix(pathname = window.location.pathname): string {
  return appPath.exec(pathname)?.[1] ?? "";
}

const BASE = `${tenantPrefix()}/app`;

/** A page of the workspace. path is "customers" or "customers/:id/:tab?", and the page gets the parts with names as properties. */
export type Page = {
  path: string;
  /** Who may see it. */
  perm?: string;
  load: () => Promise<{ default: Component<any> }>;
};

/** The address of a page in the workspace: link("customers/cus_1"). Links are plain <a href>. */
export const link = (path: string) => (path ? `${BASE}/${path}` : BASE);

/** One router for the pages of the workspace and its areas. */
let router: Router<Route & { perm?: string }>;
export function openPages(pages: Page[]) {
  router = new Router(pages.map((page) => ({ ...page, path: link(page.path) })));
  return router;
}

/** Opens a page without a click. */
export const go = (path: string, options?: { replace?: boolean }) => router.navigate(link(path), options);

/** The current page inside the workspace, without its query: "customers/cus_1", or "" for the first one. */
export const path = () => router.path.slice(BASE.length).replace(/^\/+|\/+$/g, "");

/** What the page's address says after the ?, such as a list's filters, so a filtered list can be shared and Back works. */
export const query = () => router.search;
/** Changes some of it; an empty value is left out. */
export function setQuery(change: Record<string, string>) {
  const next = new URLSearchParams(router.search);
  for (const [name, value] of Object.entries(change)) {
    if (value) next.set(name, value);
    else next.delete(name);
  }
  router.setSearch(next, { replace: true });
}

/** Asks before the page is left, as long as mayLeave says no: $effect(() => guard(() => !changed || …)). */
export const guard = (mayLeave: () => boolean) => router.guard(mayLeave);
