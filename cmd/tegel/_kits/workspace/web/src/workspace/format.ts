import { useMemo } from "react";
import { useLingui } from "@lingui/react";

// English is British, with the day before the month, like the server's.
const region: Record<string, string> = { en: "en-GB", sv: "sv-SE" };

// useFormat writes dates, numbers and amounts in the reader's language.
export function useFormat() {
  const { i18n } = useLingui();
  const locale = region[i18n.locale] ?? i18n.locale;
  return useMemo(() => {
    const date = (d: Date | string, o: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat(locale, o).format(typeof d === "string" ? day(d) : d);
    return {
      locale,
      // date: 5 March 2026. shortDate: 5 Mar, with the year unless it's this one.
      date: (d: Date | string) => date(d, { day: "numeric", month: "long", year: "numeric" }),
      shortDate: (d: Date | string) => {
        const at = typeof d === "string" ? day(d) : d;
        return date(at, { day: "numeric", month: "short", year: at.getFullYear() === new Date().getFullYear() ? undefined : "numeric" });
      },
      // month: December 2026, from a date or 2026-12.
      month: (d: string) => date(`${d.slice(0, 7)}-01`, { month: "long", year: "numeric" }),
      shortMonth: (d: string) => date(`${d.slice(0, 7)}-01`, { month: "short" }),
      time: (d: Date | string) => date(d, { hour: "2-digit", minute: "2-digit" }),
      weekday: (d: Date | string) => date(d, { weekday: "long", day: "numeric", month: "long" }),
      // ago: yesterday, 3 days ago, in 2 days.
      ago: (d: Date | string) => new Intl.RelativeTimeFormat(locale, { numeric: "auto" }).format(daysFromNow(d), "day"),
      number: (n: number) => new Intl.NumberFormat(locale).format(n),
      // percent takes a share of 1: 0.85 is 85% in English and 85 % in Swedish.
      percent: (share: number) => new Intl.NumberFormat(locale, { style: "percent" }).format(share),
      // money takes the amount in the currency's smallest unit (öre), and
      // leaves out ,00, or with whole every öre.
      money: (minor: number, currency: string, whole = false) => {
        const f = new Intl.NumberFormat(locale, { style: "currency", currency });
        const unit = 10 ** (f.resolvedOptions().maximumFractionDigits ?? 2);
        return minor % unit && !whole ? f.format(minor / unit) : new Intl.NumberFormat(locale, { style: "currency", currency, maximumFractionDigits: 0 }).format(minor / unit);
      },
      // amount is money without the currency, for an input.
      amount: (value: number, currency: string) => new Intl.NumberFormat(locale, { minimumFractionDigits: value % minor(currency) ? 2 : 0, maximumFractionDigits: 2 }).format(value / minor(currency)),
      size: (bytes: number) => (bytes < 1e6 ? `${new Intl.NumberFormat(locale).format(Math.ceil(bytes / 1000))} kB` : `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(bytes / 1e6)} MB`),
    };
  }, [locale]);
}

// minor is how many of a currency's smallest unit make one: 100 for SEK.
export function minor(currency: string): number {
  return 10 ** (new Intl.NumberFormat("en", { style: "currency", currency }).resolvedOptions().maximumFractionDigits ?? 2);
}

// parseMoney reads an amount as people write it, "12 500", "12,500" or
// "12 500,50", in the currency's smallest unit; null if it isn't one.
// One or two digits after the last mark are öre; three are thousands.
export function parseMoney(text: string, currency: string): number | null {
  const s = text.replace(/[\s\u00a0\u202f']/g, "");
  const m = /^(\d{1,3}(?:[.,]?\d{3})*|\d+)(?:[.,](\d{1,2}))?$/.exec(s);
  if (!m) return null;
  const amount = Math.round(Number(`${m[1].replace(/[.,]/g, "")}.${m[2] ?? "0"}`) * minor(currency));
  return Number.isSafeInteger(amount) ? amount : null;
}

// isoDay is the date, days from now, as 2026-12-31.
export function isoDay(days = 0): string {
  const d = new Date();
  d.setDate(d.getDate() + days);
  return [d.getFullYear(), String(d.getMonth() + 1).padStart(2, "0"), String(d.getDate()).padStart(2, "0")].join("-");
}

// day reads YYYY-MM-DD as that day here, not at midnight UTC, and anything
// longer as a moment.
export function day(s: string): Date {
  return new Date(s.length === 10 ? `${s}T00:00:00` : s);
}

// daysFromNow counts calendar days: yesterday evening is -1.
export function daysFromNow(d: Date | string): number {
  const at = new Date(typeof d === "string" ? day(d) : d);
  const now = new Date();
  return Math.round((Date.UTC(at.getFullYear(), at.getMonth(), at.getDate()) - Date.UTC(now.getFullYear(), now.getMonth(), now.getDate())) / 86_400_000);
}
