import { format, msg, t, type Text } from "../workspace";
import type { Category, Change, EstimateScheme, FieldKind, LinkKind } from "./api";
import { nameOf } from "./names.svelte";

const tenth = (n: number) => Math.round(n * 10) / 10;

// Amounts, with at most one decimal, and days in the reader's language.
export const num = (n: number) => format.number(tenth(n));
export const tasks = (n: number) => t("{n, plural, one {# task} other {# tasks}}", { n: tenth(n) });
export const points = (n: number) => t("{n, plural, one {# point} other {# points}}", { n: tenth(n) });
export const days = (n: number) => t("{n, plural, one {# day} other {# days}}", { n: tenth(n) });
export const range = (from: string, to: string) => `${format.shortDate(from)} – ${format.shortDate(to)}`;
/** "Mon 21 Dec" */
export const weekday = (day: string) => new Intl.DateTimeFormat(format.locale(), { weekday: "short", day: "numeric", month: "short", timeZone: "UTC" }).format(Date.parse(`${day}T00:00:00Z`));
/** "December", or "Dec" */
export const monthName = (day: string, short: boolean) => new Intl.DateTimeFormat(format.locale(), { month: short ? "short" : "long", timeZone: "UTC" }).format(Date.parse(`${day}T00:00:00Z`));
/** The day, or the time when it was today. */
export const when = (at: string) => (new Date(at).toDateString() === new Date().toDateString() ? format.time(at) : format.shortDate(at));
export const blockedBy = (n: number) => t("blocked by {n}", { n });

/** What a status can count as. Not the names of those a tracker starts with: several can count as the same. */
export const categories: Record<Category, Text> = {
  todo: msg("Not started"),
  in_progress: msg("Under way"),
  blocked: msg("Held up"),
  done: msg("Finished", "a kind of status"),
};
export const categoryOptions = () => (Object.keys(categories) as Category[]).map((value) => ({ value, label: t(categories[value]) }));

export const schemes: { id: EstimateScheme; name: Text; text: Text }[] = [
  { id: "points", name: msg("Points"), text: msg("A number per task") },
  { id: "sizes", name: msg("Sizes"), text: msg("XS to XL, each worth a number of points") },
  { id: "none", name: msg("No estimates"), text: msg("Progress counts the tasks") },
];

export const kinds: { id: FieldKind; name: Text }[] = [
  { id: "text", name: msg("Text") },
  { id: "number", name: msg("Number", "a kind of field") },
  { id: "select", name: msg("One of several") },
  { id: "multi_select", name: msg("Several") },
  { id: "date", name: msg("Date") },
  { id: "person", name: msg("Person", "a kind of field") },
  { id: "url", name: msg("Web address") },
];

export const roles = [
  { id: "tracker-viewer", name: msg("Can see") },
  { id: "tracker-member", name: msg("Can work") },
  { id: "tracker-lead", name: msg("Leads") },
];
export const roleOptions = () => roles.map((r) => ({ value: r.id, label: t(r.name) }));
export const roleName = (id: string) => t(roles.find((r) => r.id === id)?.name ?? { message: id });

/** What a link says about the task: "is blocked by". */
export const links: { id: LinkKind; name: Text }[] = [
  { id: "blocks", name: msg("blocks") },
  { id: "blocked_by", name: msg("is blocked by") },
  { id: "relates", name: msg("relates to") },
  { id: "duplicates", name: msg("duplicates") },
  { id: "duplicated_by", name: msg("is duplicated by") },
];
export const linkName = (id: string) => {
  const name = links.find((l) => l.id === id)?.name;
  return name ? t(name) : "";
};

const fields: Record<string, Text> = {
  title: msg("the title"),
  status: msg("the status"),
  type: msg("the type"),
  estimate: msg("the estimate"),
  size: msg("the size"),
  project: msg("the project"),
  reporter: msg("who reported it"),
  start: msg("the start"),
  due: msg("the due date"),
};

/**
 * What somebody did, to go after their name. Each is a whole sentence, for
 * languages with another order of words. `label` names a status and such by
 * id, and `field` a field of the project.
 */
export function did(h: Change, label: (id: string) => string, field: (id: string) => string | undefined): string {
  const own = h.field.startsWith("field:");
  const value = (v: string) => {
    if (v && (h.field === "start" || h.field === "due")) return format.shortDate(v);
    return ["status", "type", "period", "project"].includes(h.field) ? label(v) : v;
  };
  const [old, now] = [value(h.old), value(h.new)];
  switch (h.field) {
    case "assignee": {
      const who = nameOf(h.new || h.old) || t("somebody");
      return h.new ? t("gave this to {who}", { who }) : t("took this from {who}", { who });
    }
    case "link": {
      const link = linkName((h.new || h.old).split(":")[0]);
      return h.new ? t("added a link ({link})", { link }) : t("removed a link ({link})", { link });
    }
    case "created":
      return t("created this");
    case "archived":
      return t("archived this");
    case "restored":
      return t("restored this");
    case "parent":
      return h.new ? t("moved this under another task") : t("moved this to the top level");
    case "description":
      return t("changed the description");
    case "attachment":
      return h.new ? t("attached {now}", { now }) : t("removed {old}", { old });
    case "labels":
      return h.new ? t("changed the labels to {now}", { now }) : t("removed the labels");
    case "period":
      return h.new ? t("planned this for {now}", { now }) : t("took this out of {old}", { old });
  }
  const what = own ? (field(h.field.slice(6)) ?? t("a field that is gone")) : fields[h.field] ? t(fields[h.field]) : h.field;
  if (!h.new) return t("cleared {what}", { what });
  if (!h.old || own) return t("set {what} to {now}", { what, now });
  return t("changed {what} from {old} to {now}", { what, old, now });
}
