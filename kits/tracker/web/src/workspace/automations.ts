import Bell from "@lucide/svelte/icons/bell";
import Zap from "@lucide/svelte/icons/zap";
import type { Component } from "svelte";
import type { AutomationForm, AutomationRule, Run } from "./api";
import { workspace } from "./current.svelte";
import { daysFromNow, format } from "./format";
import { t } from "./language.svelte";

export const HERE = "settings/automations";

export type Condition = AutomationRule["conditions"][number];
export type RuleAction = AutomationRule["actions"][number];
export type FormField = AutomationForm["subjects"][number]["fields"][number];
export type Op = Condition["op"];

/** Amounts are stored in hundredths, whatever the currency. */
export const CENTS = "SEK";

const low = (s: string) => s.charAt(0).toLowerCase() + s.slice(1);
export const noValue = (op: Op) => op === "empty" || op === "not_empty";

/** The icon of what an automation can do. */
export function icon(action = ""): Component {
  const icons: Record<string, Component> = Object.assign({ "workspace.notify": Bell }, ...workspace.areas.map((area) => area.actions));
  return icons[action] ?? Zap;
}

/** A moment, briefly: the time today, else the date. */
export const when = (at: string) => (daysFromNow(at) === 0 ? format.time(new Date(at)) : format.shortDate(new Date(at)));

export const statuses = (): Record<Run["status"], string> => ({ done: t("Done"), waiting: t("Waiting"), skipped: t("Skipped"), failed: t("Failed"), stopped: t("Stopped") });

/** What a run did, or why it didn't. */
export function why(run: Run): string {
  if (run.status === "waiting") {
    const at = new Date(run.at);
    return at > new Date() ? t("Runs on {day} at {time}, if it still matches", { day: format.date(at), time: format.time(at) }) : t("Will run soon");
  }
  const reasons: Record<Exclude<Run["reason"], "">, string> = {
    gone: t("What it was about is gone"),
    conditions: t("The conditions no longer matched after the wait"),
    again: t("It happened again, so the wait started over"),
    refused: run.message,
    error: t("Something went wrong, also when it was tried again"),
    unknown: t("The service can't do this any more"),
    paused: t("The automation was turned off"),
    deleted: t("The automation was removed"),
    changed: t("The automation got another start"),
    access: t("The member who made the automation isn't allowed to see this"),
    loop: t("The automation had set itself off"),
    limit: t("It ran too many times in an hour, and was turned off"),
  };
  const did = run.did.map((s, i) => (i ? low(s) : s)).join(", ");
  const reason = run.reason ? reasons[run.reason] : "";
  return [did, [run.action, reason].filter(Boolean).join(": ")].filter(Boolean).join(" · ");
}

export const ops = (kind: FormField["kind"]): Record<Op, string> => ({
  is: t("is"),
  is_not: t("is not"),
  over: kind === "date" ? t("is after") : t("is over"),
  under: kind === "date" ? t("is before") : t("is under"),
  contains: t("contains"),
  empty: t("is empty"),
  not_empty: t("is filled in"),
});

export const units = { day: 86_400_000, hour: 3_600_000, minute: 60_000 } as const;
export type Unit = keyof typeof units;

/** Writes a wait in the largest unit that divides it. */
export function split(ms: number): [number, Unit] {
  const unit = (Object.keys(units) as Unit[]).find((u) => ms % units[u] === 0) ?? "minute";
  return [Math.max(1, Math.round(ms / units[unit])), unit];
}

/** The kind of record an event is about. */
export const subjectOf = (form: AutomationForm, event: string) => form.subjects.find((s) => s.id === form.events.find((e) => e.id === event)?.subject);

/** Puts a rule into words. person gives a member's name. */
export function words(form: AutomationForm, rule: AutomationRule, person: (id: string) => string): string {
  const event = form.events.find((e) => e.id === rule.event);
  const fields = subjectOf(form, rule.event)?.fields ?? [];
  const value = (field: FormField, v: string) => {
    switch (field.kind) {
      case "choice":
        return field.options.find((o) => o.id === v)?.name ?? "?";
      case "person":
        return person(v);
      case "money":
        return format.amount(Number(v), CENTS);
      case "date":
        return format.date(v);
      default:
        return v;
    }
  };
  const conditions = rule.conditions.flatMap((c) => {
    const field = fields.find((x) => x.id === c.field);
    if (!field || (!noValue(c.op) && !c.value)) return [];
    return [[low(field.label), ops(field.kind)[c.op], noValue(c.op) ? "" : value(field, c.value)].filter(Boolean).join(" ")];
  });
  const actions = rule.actions.flatMap((a) => form.actions.find((x) => x.id === a.type)?.label ?? []).map(low);
  if (!event || actions.length === 0) return "";
  const list = new Intl.ListFormat(format.locale(), { type: "conjunction" });
  const what = low(event.label);
  const start = conditions.length ? t("When {what}, if {match}", { what, match: list.format(conditions) }) : t("When {what}", { what });
  const then = list.format(actions);
  if (!rule.waitMs) return t("{start}: {then}.", { start, then });
  const [n, unit] = split(rule.waitMs);
  const wait = unit === "day" ? t("{n, plural, one {# day} other {# days}}", { n }) : new Intl.NumberFormat(format.locale(), { style: "unit", unit, unitDisplay: "long" }).format(n);
  return conditions.length ? t("{start}, wait {wait}, check again and then {then}.", { start, wait, then }) : t("{start}, wait {wait} and then {then}.", { start, wait, then });
}
