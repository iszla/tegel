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
      time: (d: Date | string) => date(d, { hour: "2-digit", minute: "2-digit" }),
      weekday: (d: Date | string) => date(d, { weekday: "long", day: "numeric", month: "long" }),
      // ago: yesterday, 3 days ago, in 2 days.
      ago: (d: Date | string) => new Intl.RelativeTimeFormat(locale, { numeric: "auto" }).format(daysFromNow(d), "day"),
      number: (n: number) => new Intl.NumberFormat(locale).format(n),
      // money takes the amount in the currency's smallest unit (öre), and
      // leaves out ,00.
      money: (minor: number, currency: string) => {
        const f = new Intl.NumberFormat(locale, { style: "currency", currency });
        const unit = 10 ** (f.resolvedOptions().maximumFractionDigits ?? 2);
        return minor % unit ? f.format(minor / unit) : new Intl.NumberFormat(locale, { style: "currency", currency, maximumFractionDigits: 0 }).format(minor / unit);
      },
    };
  }, [locale]);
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
