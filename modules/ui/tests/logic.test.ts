import { afterEach, describe, expect, it, vi } from 'vitest'
import { ticks } from '../browser/ui/chart'
import { currentItem } from '../browser/ui/nav'
import { parseNumber } from '../browser/ui/number'
import { theme } from '../browser/ui/page.svelte'
import { endOf, move, startOf, today, weekOf } from '../browser/ui/period'
import { resolvePlace } from '../browser/ui/popup'
import { shortcuts } from '../browser/ui/shortcuts'
import { toast } from '../browser/ui/toast.svelte'
import { language } from '../browser/ui/words.svelte'

describe('parseNumber', () => {
  it.each([
    ['1 234,5', 'sv', 1234.5], ['1\u00a0234,5', 'sv', 1234.5], ['1,234.5', 'en', 1234.5], ['1.234,5', 'de', 1234.5],
    ['1,234', 'en', 1234], ['1,234', 'sv', 1.234], ['1.234', 'de', 1234], ['1,5', 'en', 1.5], ['−3', 'sv', -3], ['.5', 'en', 0.5], ['7', 'en', 7], ['1,234,567', 'en', 1234567],
  ])('reads %s in %s', (text, locale, number) => expect(parseNumber(text, locale)).toBe(number))
  it.each(['', '-', 'abc', '1,2,3', '12x', '1.2.3'])('refuses “%s”', (text) => expect(parseNumber(text, 'en')).toBeUndefined())
})

describe('periods', () => {
  it('begins weeks on Monday and moves over the ends of years', () => {
    expect(startOf('week', '2026-12-27')).toBe('2026-12-21')
    expect(move('week', '2026-12-30', 1)).toBe('2027-01-04')
    expect(move('month', '2026-01-31', 1)).toBe('2026-02-01')
    expect(move('year', '2026-06-01', -1)).toBe('2025-01-01')
    expect([endOf('month', '2028-02-10'), endOf('week', '2026-12-26'), endOf('year', '2026-03-01')]).toEqual(['2028-02-29', '2026-12-27', '2026-12-31'])
  })
  it('numbers weeks as ISO does', () => {
    expect(weekOf('2026-12-31')).toEqual({ week: 53, year: 2026 })
    expect(weekOf('2025-12-29')).toEqual({ week: 1, year: 2026 })
    expect(weekOf('2027-01-01')).toEqual({ week: 53, year: 2026 })
  })
  it('takes today from the reader’s clock', () => expect(today(new Date(2026, 11, 26, 23, 59))).toBe('2026-12-26'))
})

describe('resolvePlace', () => {
  const view = { width: 400, height: 600 }
  it('lines up on the anchor’s side of the window and stays inside', () => {
    expect(resolvePlace({ left: 20, right: 60, top: 10, bottom: 40 }, { width: 200, height: 100 }, view).left).toBe(20)
    expect(resolvePlace({ left: 340, right: 380, top: 10, bottom: 40 }, { width: 200, height: 100 }, view).left).toBe(180)
    expect(resolvePlace({ left: 20, right: 60, top: 10, bottom: 40 }, { width: 390, height: 100 }, view).left).toBe(8)
  })
  it('opens upwards when there is more room, and no higher than that', () => {
    expect(resolvePlace({ left: 0, right: 40, top: 500, bottom: 530 }, { width: 100, height: 200 }, view).top).toBe(296)
    expect(resolvePlace({ left: 0, right: 40, top: 500, bottom: 530 }, { width: 100, height: 900 }, view)).toMatchObject({ top: 8, room: 488 })
    expect(resolvePlace({ left: 0, right: 40, top: 100, bottom: 130 }, { width: 100, height: 900 }, view)).toMatchObject({ top: 134, room: 458 })
  })
})

it('puts round numbers on an axis, up to the largest value', () => {
  expect(ticks(7)).toEqual([0, 2, 4, 6, 8])
  expect(ticks(100)).toEqual([0, 25, 50, 75, 100])
  expect(ticks(0.3)).toEqual([0, 0.1, 0.2, 0.3])
  expect(ticks(0)).toEqual([0, 1])
  // There is no half book.
  expect(ticks(1, true)).toEqual([0, 1])
  expect(ticks(9, true)).toEqual([0, 5, 10])
  expect(ticks(7, true)).toEqual([0, 2, 4, 6, 8])
})

it('finds the page an address is under', () => {
  const [home, books, one] = [{ href: '/', label: '' }, { href: '/books', label: '' }, { href: '/books/new', label: '' }]
  const groups = [{ items: [home, books, one] }]
  expect(currentItem(groups, '/')).toBe(home)
  expect(currentItem(groups, '/books/5')).toBe(books)
  expect(currentItem(groups, '/books/new')).toBe(one)
  expect(currentItem(groups, '/bookshelf')).toBeUndefined()
  const first = { href: '/app', label: '', exact: true }
  expect(currentItem([{ items: [first] }], '/app')).toBe(first)
  expect(currentItem([{ items: [first] }], '/app/week')).toBeUndefined()
})

describe('shortcuts', () => {
  const press = (listener: (e: KeyboardEvent) => void, key: string, init: KeyboardEventInit = {}, target: Element = document.body) => {
    const event = new KeyboardEvent('keydown', { key, cancelable: true, bubbles: true, ...init })
    target.addEventListener('keydown', (e) => listener(e as KeyboardEvent), { once: true })
    target.dispatchEvent(event)
    return event.defaultPrevented
  }
  afterEach(() => { document.body.innerHTML = '' })
  it('knows single keys, pairs and Ctrl or Cmd', () => {
    const [find, home] = [vi.fn(), vi.fn()]
    const listener = shortcuts({ 'mod+k': find, '/': find, 'g h': home })
    expect(press(listener, '/')).toBe(true)
    press(listener, 'k', { metaKey: true })
    expect(find).toHaveBeenCalledTimes(2)
    press(listener, 'h')
    expect(home).not.toHaveBeenCalled()
    press(listener, 'g')
    press(listener, 'h')
    expect(home).toHaveBeenCalledOnce()
  })
  it('leaves typing and dialogs alone', () => {
    const run = vi.fn()
    const listener = shortcuts({ '/': run, 'mod+k': run })
    document.body.innerHTML = '<input>'
    press(listener, '/', {}, document.querySelector('input')!)
    expect(run).not.toHaveBeenCalled()
    press(listener, 'k', { ctrlKey: true }, document.querySelector('input')!)
    expect(run).toHaveBeenCalledOnce()
    document.body.innerHTML = '<dialog open></dialog>'
    press(listener, '/')
    expect(run).toHaveBeenCalledOnce()
    document.body.innerHTML = '<dialog open class="ui-panel"></dialog>'
    press(listener, '/')
    expect(run).toHaveBeenCalledTimes(2)
    document.body.innerHTML = '<input type="checkbox">'
    press(listener, '/', {}, document.querySelector('input')!)
    expect(run).toHaveBeenCalledTimes(3)
  })
})

it('keeps three toasts, each for a while and longer while it is read', () => {
  vi.useFakeTimers()
  for (const text of ['one', 'two', 'three', 'four']) toast.ok(text)
  expect(toast.list.map((message) => message.text)).toEqual(['two', 'three', 'four'])
  toast.pause(toast.list[0].id)
  vi.advanceTimersByTime(5000)
  expect(toast.list.map((message) => message.text)).toEqual(['two'])
  toast.clear()
})

it('remembers the theme that was chosen, and forgets it for the system’s', () => {
  theme.set('dark')
  expect([document.documentElement.dataset.theme, localStorage.getItem('theme')]).toEqual(['dark', 'dark'])
  theme.set('system')
  expect([document.documentElement.dataset.theme, localStorage.getItem('theme')]).toEqual([undefined, null])
})

it('speaks the language of the page, with a service’s own words in front', async () => {
  document.documentElement.lang = 'sv'
  await vi.waitFor(() => expect(language.t.close).toBe('Stäng'))
  language.replace({ close: 'Klart' })
  expect([language.t.close, language.t.save]).toEqual(['Klart', 'Spara'])
  language.replace({})
  document.documentElement.lang = 'fi'
  await vi.waitFor(() => expect(language.t.close).toBe('Close'))
})
