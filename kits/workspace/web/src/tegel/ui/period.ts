// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:ed4f8add8ca9699fd3a4ff9533c865c28714ab2284c84c67971ebf3681dc0291
/** Days are "2026-12-26", so no time zone moves them. */
export type PeriodKind = 'day' | 'week' | 'month' | 'year'

const parse = (day: string) => new Date(`${day}T00:00:00Z`)
const write = (date: Date) => date.toISOString().slice(0, 10)

/** Today, where the reader is. */
export function today(now = new Date()) {
  return write(new Date(Date.UTC(now.getFullYear(), now.getMonth(), now.getDate())))
}

/** The first day of the period that `day` is in. Weeks begin on Monday. */
export function startOf(kind: PeriodKind, day: string) {
  const date = parse(day)
  if (kind === 'week') date.setUTCDate(date.getUTCDate() - ((date.getUTCDay() + 6) % 7))
  if (kind === 'month' || kind === 'year') date.setUTCDate(1)
  if (kind === 'year') date.setUTCMonth(0)
  return write(date)
}

/** The first day of the period `by` periods from the one `day` is in. */
export function move(kind: PeriodKind, day: string, by: number) {
  const date = parse(startOf(kind, day))
  if (kind === 'day') date.setUTCDate(date.getUTCDate() + by)
  if (kind === 'week') date.setUTCDate(date.getUTCDate() + 7 * by)
  if (kind === 'month') date.setUTCMonth(date.getUTCMonth() + by)
  if (kind === 'year') date.setUTCFullYear(date.getUTCFullYear() + by)
  return write(date)
}

/** The last day of the period that `day` is in. */
export const endOf = (kind: PeriodKind, day: string) => move('day', move(kind, day, 1), -1)

/** The ISO week, and the year it belongs to: 29 December can be in week 1 of the next. */
export function weekOf(day: string) {
  const thursday = parse(startOf('week', day))
  thursday.setUTCDate(thursday.getUTCDate() + 3)
  const year = thursday.getUTCFullYear()
  return { week: 1 + Math.floor((thursday.getTime() - Date.UTC(year, 0, 1)) / 604_800_000), year }
}

export function formatDay(day: string, locale: string, options: Intl.DateTimeFormatOptions) {
  const text = new Intl.DateTimeFormat(locale, { ...options, timeZone: 'UTC' }).format(parse(day))
  return text.charAt(0).toLocaleUpperCase(locale) + text.slice(1)
}
