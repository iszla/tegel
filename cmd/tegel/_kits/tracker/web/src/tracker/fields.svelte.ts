import { SvelteMap } from "svelte/reactivity";
import { api, type Field } from "./api";

// Each project's own fields, of which the server sends those the reader may see.
const known = new SvelteMap<string, Field[]>();
const asking = new Set<string>();

/** The fields of some projects, by id. Those that aren't here yet are fetched. */
export function fieldsOf(projects: string[]): Map<string, Field> {
  const all = new Map<string, Field>();
  for (const project of new Set(projects.filter(Boolean))) {
    const fields = known.get(project);
    for (const field of fields ?? []) all.set(field.id, field);
    if (fields || asking.has(project)) continue;
    asking.add(project);
    api
      .fields(project)
      .catch((): Field[] => []) // hidden or gone
      .then((found) => {
        asking.delete(project);
        known.set(project, found);
      });
  }
  return all;
}

/** Fetches them again, after somebody changed them. */
export const forgetFields = () => known.clear();

/** Those a task has: its project's, for its type. */
export const fieldsFor = (all: Map<string, Field>, project: string, type: string) =>
  [...all.values()].filter((f) => f.projectId === project && (!f.typeIds?.length || f.typeIds.includes(type))).sort((a, b) => (a.position ?? 0) - (b.position ?? 0));
