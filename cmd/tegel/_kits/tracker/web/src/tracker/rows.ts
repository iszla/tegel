import { and, leaf, type Filter, type Task } from "./api";

/** The list's filters as the address has them (?project=…&mine=1) for the server. `me` is the reader. */
export function toFilter(q: URLSearchParams, me: string): Filter {
  const parts: Filter[] = [];
  for (const field of ["project", "type", "category", "label"]) {
    const value = q.get(field);
    if (value) parts.push(leaf(field, value));
  }
  if (q.get("mine")) parts.push(leaf("assignee", me));
  const text = q.get("q")?.trim();
  if (text) parts.push(leaf("text", text));
  if (q.get("top")) parts.push(leaf("parent", ""));
  if (q.get("archived")) parts.push(leaf("archived", "yes"));
  return and(...parts);
}

/** A row of a list. As a tree, what is above a match is there too, as `context`, so that every match keeps its place. */
export type Row = { task: Task; depth: number; context: boolean; under: number };

/** Things by what `key` says of them, in the order they come. */
export function groupBy<T>(all: T[], key: (one: T) => string): Map<string, T[]> {
  const groups = new Map<string, T[]>();
  for (const one of all) groups.set(key(one), [...(groups.get(key(one)) ?? []), one]);
  return groups;
}

/** The rows of a tree, without those under a `folded` task. */
export function treeRows(tasks: Task[], context: Task[], folded: ReadonlySet<string>): Row[] {
  const all = new Map<string, { task: Task; context: boolean }>();
  for (const task of context) all.set(task.id, { task, context: true });
  for (const task of tasks) all.set(task.id, { task, context: false });
  const under = groupBy([...all.values()], ({ task }) => (all.has(task.parentId) ? task.parentId : ""));
  const rows: Row[] = [];
  const add = (parent: string, depth: number) => {
    for (const { task, context } of under.get(parent) ?? []) {
      rows.push({ task, depth, context, under: under.get(task.id)?.length ?? 0 });
      if (!folded.has(task.id)) add(task.id, depth + 1);
    }
  };
  add("", 0);
  return rows;
}

/** How much of a task is done, 0 to 1: of the points under it, else of the tasks, else of itself. */
export function doneShare({ progress: p, category }: Task): number {
  if (p.points > 0) return p.donePoints / p.points;
  return p.total > 0 ? p.done / p.total : Number(category === "done");
}
