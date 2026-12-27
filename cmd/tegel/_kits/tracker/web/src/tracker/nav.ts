import { go, link, path, query } from "../workspace";

// Where things are in the tracker.
export const taskLink = (key: string) => link(`tracker/tasks/${encodeURIComponent(key)}`);
export const listLink = (filter: Record<string, string> = {}) => {
  const q = new URLSearchParams(filter).toString();
  return link(`tracker/tasks${q && `?${q}`}`);
};
export const boardLink = (id: string) => link(`tracker/boards/${encodeURIComponent(id)}`);
export const settingsPath = (key: string, section = "") => `tracker/projects/${encodeURIComponent(key)}/settings${section && `/${section}`}`;

// Pages that show a task at their side, with its key in the address, ?task=BE-12.
const peeks = () => /^tracker\/(tasks|boards\/[^/]+|planning(\/[^/]+)?|roadmap|week)$/.test(path());

/** The task beside the page, "" for none. */
export const peeked = () => (peeks() ? (query().get("task")?.toUpperCase() ?? "") : "");

/** What is after the ? without the task beside the page: a list's filters. */
export function filters(): URLSearchParams {
  const q = new URLSearchParams(query());
  q.delete("task");
  return q;
}
const peekPath = (key: string) => {
  const q = filters();
  if (key) q.set("task", key);
  return `${path()}${q.size ? `?${q}` : ""}`;
};

/** The address of a task beside the page, or its own page where there is no room for one. */
export const peekLink = (key: string) => (peeks() ? link(peekPath(key)) : taskLink(key));
export const openTask = (key: string) => go(peeks() ? peekPath(key) : `tracker/tasks/${encodeURIComponent(key)}`);
export const closePeek = () => go(peekPath(""));
