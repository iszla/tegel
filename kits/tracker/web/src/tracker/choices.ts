import { t } from "../workspace";
import { and, api, leaf, type Category, type Filter } from "./api";
import { catalog } from "./catalog.svelte";
import { remember } from "./names.svelte";

/** Something to pick, with the icon of the person, the type or the status that it is. */
export type Choice = { id: string; label: string; hint?: string; person?: string; type?: string; category?: Category; key?: string };

export const statusChoices = (): Choice[] => catalog.statuses.map((s) => ({ id: s.id, label: s.name, category: s.category }));
export const typeChoices = (): Choice[] => catalog.types.map((x) => ({ id: x.id, label: x.name, type: x.id }));
export const projectChoices = (): Choice[] => catalog.projects.map((p) => ({ id: p.id, label: p.name, hint: p.key }));

/**
 * People by name. "Nobody" is first, unless somebody else is searched for:
 * a name that matches no one must not take the task from who has it.
 */
export async function findPeople(text: string): Promise<Choice[]> {
  const people = await api.people(text);
  remember(people);
  const nobody = t("Nobody");
  const none = nobody.toLowerCase().startsWith(text.trim().toLowerCase()) ? [{ id: "", label: nobody, person: "" }] : [];
  return [...none, ...people.map((p) => ({ id: p.id, label: p.name, person: p.id }))];
}
/** People, without "Nobody". */
export const findSomebody = async (text: string) => (await findPeople(text)).filter((p) => p.id);

/** Tasks of some types by their text, after `none`, which stands for no task. */
export async function findTasks(text: string, types: string[], none = "", ...more: Filter[]): Promise<Choice[]> {
  if (types.length === 0) return [];
  const words = text.trim();
  const found = await api.query({ filter: and(leaf("type", ...types), ...(words ? [leaf("text", words)] : []), ...more), limit: 20 });
  return [...(none && !words ? [{ id: "", label: none }] : []), ...found.map((x) => ({ id: x.id, label: x.title, hint: x.key, type: x.typeId }))];
}
