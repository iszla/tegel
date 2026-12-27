// Days as "2026-12-31" and in milliseconds. They have no time zone, so they are counted in UTC.
export const DAY = 86_400_000;
export const utc = (day: string) => Date.parse(`${day}T00:00:00Z`);
export const iso = (ms: number) => new Date(ms).toISOString().slice(0, 10);
/** The Monday of a day's week. */
export const monday = (day: string) => iso(utc(day) - ((new Date(utc(day)).getUTCDay() + 6) % 7) * DAY);
export const addDays = (day: string, n: number) => iso(utc(day) + n * DAY);
/** The first of the month that is `n` after a day's. */
export const addMonths = (day: string, n: number) => iso(Date.UTC(Number(day.slice(0, 4)), Number(day.slice(5, 7)) - 1 + n, 1));

/** Reads 90m, 1.5h, 1h 30m, 1:30 or a number of hours as minutes. "" is 0, and null is for what it can't read. */
export function parseDuration(text: string): number | null {
  const s = text.trim().toLowerCase().replace(",", ".");
  if (!s) return 0;
  const clock = /^(\d+):([0-5]\d)$/.exec(s);
  if (clock) return Number(clock[1]) * 60 + Number(clock[2]);
  const parts = /^(?:(\d+(?:\.\d+)?)\s*(?:h|t(?:im)?))?\s*(?:(\d+)\s*m(?:in)?)?$/.exec(s);
  if (parts && (parts[1] || parts[2])) return Math.round(Number(parts[1] ?? 0) * 60 + Number(parts[2] ?? 0));
  return /^\d+(\.\d+)?$/.test(s) ? Math.round(Number(s) * 60) : null;
}

/** "1 h 30 min", and nothing for no time. */
export function formatDuration(minutes: number): string {
  const [h, m] = [Math.floor(minutes / 60), minutes % 60];
  return [h && `${h} h`, m && `${m} min`].filter(Boolean).join(" ");
}
