// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:fc860741351c58adac6880da5a8a99bb6db15c98c1b9b617253897ac3781c408
/**
 * Reads a number as people write it, in any of the usual ways: "1 234,5",
 * "1,234.5", "1234.5". `locale` decides what "1,234" is. Undefined when it isn't one.
 */
export function parseNumber(text: string, locale: string): number | undefined {
  let digits = text.replace(/[\s\u00a0\u202f']/g, '').replace(/^\u2212/, '-')
  const comma = digits.lastIndexOf(',')
  const point = digits.lastIndexOf('.')
  if (comma >= 0 && point >= 0) digits = digits.replaceAll(comma > point ? '.' : ',', '')
  else {
    const group = new Intl.NumberFormat(locale).formatToParts(1234567).find((part) => part.type === 'group')?.value
    if ((group === ',' || group === '.') && new RegExp(`^-?\\d{1,3}(\\${group}\\d{3})+$`).test(digits)) digits = digits.replaceAll(group, '')
  }
  digits = digits.replace(',', '.')
  return /^[-+]?(\d+\.?\d*|\.\d+)$/.test(digits) ? Number(digits) : undefined
}
