import { SvelteMap } from "svelte/reactivity";
import { t } from "../workspace";
import { api, type Person } from "./api";

// The names that are known, kept for as long as the page is open. Those that
// are asked for in the same moment are fetched together.
const known = new SvelteMap<string, string>();
let wanted = new Set<string>();
let asking = false;

function ask(id: string) {
  if (wanted.has(id)) return;
  wanted.add(id);
  if (asking) return;
  asking = true;
  setTimeout(async () => {
    const ids = [...wanted];
    asking = false;
    const found = await api.people("", ids).catch((): Person[] => []);
    for (const id of ids) known.set(id, found.find((p) => p.id === id)?.name || id);
    for (const id of ids) wanted.delete(id);
  }, 10);
}

/** Somebody's name by id, or an app's by "app:<id>". "…" until it is known. */
export function nameOf(id: string): string {
  if (!id) return "";
  const name = known.get(id);
  if (name === undefined) ask(id);
  return name ?? "…";
}

/** Keeps names that came with something else. */
export function remember(people: Person[]) {
  for (const p of people) known.set(p.id, p.name);
}

/** Who has a role: a person, an app or everyone. */
export function subjectName(subject: string): string {
  if (subject === "group:everyone") return t("Everyone in the company");
  if (subject.startsWith("user:")) return nameOf(subject.slice(5));
  return subject.startsWith("app:") ? t("{name} (app)", { name: nameOf(subject) }) : subject;
}
