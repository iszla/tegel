import { afterEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import { render, screen } from '@testing-library/svelte'
import { createRawSnippet, tick, type Component } from 'svelte'
import { navigation } from '../browser/ui/fake-navigation'
import Pages from '../browser/ui/Pages.svelte'
import Empty from '../browser/ui/Empty.svelte'
import { matchPath, Router } from '../browser/ui/router.svelte'

// Any component with a property will do as a page.
const page = (load = async () => ({ default: Empty as Component<any> })) => load
const broken = vi.fn(async () => { throw new Error('gone') })
const router = new Router([
  ...['/', '/library', '/series', '/authors'].map((path) => ({ path, load: page() })),
  { path: '/books/:title/:icon?', load: vi.fn(page()), kind: 'admin' },
  { path: '/broken', load: broken },
])

/** Clicks what is in the link and tells whether the app took it; the rest is left to the browser. */
function click(html: string, init: MouseEventInit = {}) {
  document.body.innerHTML = html
  const before = navigation.left.length
  document.querySelector('a > *, a')!.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, ...init }))
  return navigation.left.length === before
}

afterEach(() => { document.body.innerHTML = ''; navigation.left = [] })

describe('matchPath', () => {
  it('reads and decodes parameters', () => {
    expect(matchPath('/authors/:name', '/authors/Ursula%20K.%20Le%20Guin')).toEqual({ name: 'Ursula K. Le Guin' })
    expect(matchPath('/authors/:name', '/authors/100%')).toEqual({ name: '100%' })
    expect(matchPath('/', '/')).toEqual({})
  })
  it('reads what may be left out', () => {
    expect(matchPath('/settings/:tab?/:sub?', '/settings')).toEqual({})
    expect(matchPath('/settings/:tab?/:sub?', '/settings/import/movies')).toEqual({ tab: 'import', sub: 'movies' })
    expect(matchPath('/series/:id/:tab?', '/series')).toBeNull()
    expect(matchPath('/series/:id/:tab?', '/series/5/history/x')).toBeNull()
  })
  it('tells a page from the page below it', () => {
    expect(matchPath('/books/:id', '/books/5/read')).toBeNull()
    expect(matchPath('/books/:id/read', '/books/5/read')).toEqual({ id: '5' })
  })
})

describe('router', () => {
  it('follows a click inside a link to a page of the app', () => {
    expect(click('<a href="/library?q=x"><span>Books</span></a>')).toBe(true)
    expect([router.path, router.search.get('q')]).toEqual(['/library', 'x'])
    expect(window.location.pathname).toBe('/library')
  })
  it('leaves other links to the browser', () => {
    router.navigate('/')
    expect(click('<a href="/auth/login?return_to=/">Sign in</a>')).toBe(false)
    expect(click('<a href="/docs">The server’s own</a>')).toBe(false)
    expect(click('<a href="https://example.com/">Out</a>')).toBe(false)
    expect(click('<a href="#main-content">Skip</a>')).toBe(false)
    expect(click('<a href="/library" target="_blank">Tab</a>')).toBe(false)
    expect(click('<a href="/library">Books</a>', { ctrlKey: true })).toBe(false)
    expect(router.path).toBe('/')
  })
  it('follows back and forward', async () => {
    router.navigate('/series?q=x')
    router.navigate('/authors')
    window.history.back()
    await vi.waitFor(() => expect(router.path + router.query).toBe('/series?q=x'))
  })
  it('goes back to where a page was once it is long enough, unless the reader scrolls', async () => {
    let grow = () => {}
    const stub = globalThis.ResizeObserver
    onTestFinished(() => { globalThis.ResizeObserver = stub; window.scrollY = 0 })
    globalThis.ResizeObserver = class { constructor(changed: ResizeObserverCallback) { grow = () => changed([], this) } observe() { grow() } unobserve() {} disconnect() { grow = () => {} } }
    const height = vi.spyOn(document.documentElement, 'scrollHeight', 'get').mockReturnValue(5000)
    const scrollTo = vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
    const leaveAndReturn = async () => {
      router.navigate('/series')
      window.scrollY = 700
      router.navigate('/authors')
      height.mockReturnValue(window.innerHeight)
      window.history.back()
      await vi.waitFor(() => expect(router.path).toBe('/series'))
      await new Promise((r) => setTimeout(r))
      expect(scrollTo).not.toHaveBeenCalled()
    }
    await leaveAndReturn()
    height.mockReturnValue(5000)
    grow()
    expect(scrollTo).toHaveBeenCalledWith({ top: 700, behavior: 'instant' })

    scrollTo.mockClear()
    await leaveAndReturn()
    window.dispatchEvent(new Event('wheel'))
    height.mockReturnValue(5000)
    grow()
    expect(scrollTo).not.toHaveBeenCalled()
  })
  it('stays on a page that refuses to be left, but lets its filters change', () => {
    router.navigate('/library')
    const refuse = vi.fn(() => false)
    const release = router.guard(refuse)
    router.navigate('/library?q=x')
    expect(refuse).not.toHaveBeenCalled()
    click('<a href="/authors">Authors</a>')
    expect(router.path + router.query).toBe('/library?q=x')
    release()
    click('<a href="/authors">Authors</a>')
    expect(router.path).toBe('/authors')
  })
  it('asks nothing when only a place in the page changes', () => {
    router.navigate('/books/5')
    const release = router.guard(() => false)
    router.navigate('/books/5/check')
    expect(router.path).toBe('/books/5/check')
    router.navigate('/books/6')
    expect(router.path).toBe('/books/5/check')
    release()
  })
  it('can load a page anew from the server, once and whatever is guarded', () => {
    const release = router.guard(() => false)
    router.load('/login')
    router.load('/login')
    expect(navigation.left).toEqual(['http://localhost:3000/login'])
    release()
  })
  it('knows the page at the address, and its parameters', () => {
    router.navigate('/books/5?tab=notes')
    expect(router.page).toMatchObject({ route: { path: '/books/:title/:icon?', kind: 'admin' }, params: { title: '5' } })
    expect(router.find('/nowhere')).toBeUndefined()
  })
  it('loads code ahead of time, and does not mind when it fails', async () => {
    router.prefetch('/broken')
    router.prefetch('/nowhere')
    expect(broken).toHaveBeenCalledOnce()
    await tick()
  })
})

describe('Pages', () => {
  const show = async (path: string, props = {}) => {
    router.navigate(path, { replace: true })
    render(Pages, { router, ...props })
    await new Promise((r) => setTimeout(r))
  }
  it('shows the page with its parameters and what all pages get', async () => {
    router.navigate('/books/Dune', { replace: true })
    render(Pages, { router, title: 'the address wins', children: createRawSnippet(() => ({ render: () => '<p>Shared</p>' })) })
    expect(await screen.findByText('Dune')).toBeInTheDocument()
    expect(screen.getByText('Shared')).toBeInTheDocument()
  })
  it('starts anew for another page, and not for another place in it', async () => {
    await show('/books/Dune')
    const shown = await screen.findByText('Dune')
    router.navigate('/books/Dune/check')
    await new Promise((r) => setTimeout(r))
    expect(screen.getByText('Dune')).toBe(shown)
    router.navigate('/books/Emma')
    expect(await screen.findByText('Emma')).not.toBe(shown)
    expect(shown).not.toBeInTheDocument()
  })
  it('says when a page could not be loaded', async () => {
    await show('/broken')
    expect(screen.getByRole('alert')).toHaveTextContent('This page could not be loaded.')
  })
  it('says when there is no page, in the service’s way if it has one', async () => {
    window.history.replaceState(null, '', '/nowhere')
    const lost = new Router([{ path: '/', load: page() }])
    const { unmount } = render(Pages, { router: lost })
    expect(screen.getByRole('link', { name: 'Go to the start page' })).toHaveAttribute('href', '/')
    unmount()
    render(Pages, { router: lost, missing: createRawSnippet(() => ({ render: () => '<p>Lost</p>' })) })
    expect(screen.getByText('Lost')).toBeInTheDocument()
  })
})
