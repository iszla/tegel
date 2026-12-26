import { daysFromNow, format, t } from "../workspace";
import type { Entry } from "./api";

/** Why a deal was lost, in the reader's language. */
export const reason = (id: string) =>
  ({ price: t("The price"), competitor: t("Chose someone else"), not_needed: t("No longer needed"), no_answer: t("No answer"), other: t("Something else") })[id] ?? id;

/** Yesterday, today and tomorrow by name, other days by date. */
export const near = (day: string) => (Math.abs(daysFromNow(day)) <= 1 ? upper(format.ago(day)) : format.shortDate(day));
export const upper = (text: string) => text.charAt(0).toLocaleUpperCase() + text.slice(1);

const money = (s = "") => {
  const [value, currency] = s.split(" ");
  return currency ? format.money(Number(value), currency) : s;
};

/** An entry of the timeline as a sentence about who did it. */
export function happened(e: Entry, who: string): string {
  const { what, deal, from, to, automation, reason: why } = e.data;
  // What an automation did, it did in its owner's name.
  const name = automation ? t("The automation {automation}", { automation: who }) : who;
  switch (e.kind) {
    case "note":
      return t("{name} wrote", { name });
    case "call":
      return t("{name} called", { name });
    case "meeting":
      return t("{name} had a meeting", { name });
    case "file":
      return t("{name} added files", { name });
    case "email":
      return t("{name} emailed {to}", { name, to });
  }
  switch (what) {
    case "deal_created":
      return t("{name} added the deal {deal}", { name, deal });
    case "deal_deleted":
      return t("{name} deleted the deal {deal}", { name, deal });
    case "stage":
      return t("{name} moved {deal} from {from} to {to}", { name, deal, from, to });
    case "reopened":
      return t("{name} opened {deal} again, in {to}", { name, deal, to });
    case "won":
      return t("{name} won {deal}", { name, deal });
    case "lost":
      return t("{name} lost {deal}: {why}", { name, deal, why: reason(why) });
    case "value":
      return t("{name} changed the value of {deal} from {before} to {after}", { name, deal, before: money(from), after: money(to) });
    case "customer_created":
      return t("{name} added the customer", { name });
    case "customer_archived":
      return t("{name} archived the customer", { name });
    case "customer_restored":
      return t("{name} brought the customer back", { name });
  }
  return `${name}: ${t("something changed")}`;
}
