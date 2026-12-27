// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:6b7beff0c8ee5e896071c08dff3960f83b041cff4f3cf17b8667999641aa47e5
import { tick, type Component } from 'svelte'

/** A page of the app. A service adds fields of its own, such as who may see it. */
export interface Route {
  /**
   * Such as "/books/:id/:tab?": the page gets `id` and `tab` as properties.
   * Another `id` is another page, that starts anew. Another `tab`, which may
   * be left out, is a place in the same page.
   */
  path: string
  /** Loads the page's code: `() => import('./pages/Book.svelte')`. */
  load: () => Promise<{ default: Component<any> }>
}
/** The page at an address, and the parameters in it. */
export interface Found<R extends Route = Route> {
  route: R
  params: Record<string, string>
  /** The same for every address of one page. */
  key: string
}

/** The parts of the API used here; TypeScript doesn't have it yet. */
interface NavigateEvent extends Event {
  readonly navigationType: 'push' | 'replace' | 'traverse' | 'reload'
  readonly destination: { readonly url: string; readonly key: string }
  readonly canIntercept: boolean
  readonly hashChange: boolean
  readonly downloadRequest: string | null
  readonly formData: FormData | null
  readonly signal: AbortSignal
  intercept(options: { handler?: () => Promise<void>; focusReset?: 'manual' | 'after-transition'; scroll?: 'manual' | 'after-transition' }): void
}
interface Navigation extends EventTarget {
  readonly currentEntry: { readonly key: string } | null
  navigate(url: string, options?: { history?: 'auto' | 'push' | 'replace' }): { committed: Promise<unknown>; finished: Promise<unknown> }
}
const navigation = (window as { navigation?: Navigation }).navigation

/**
 * The app's address, on the browser's Navigation API. Links are plain
 * <a href>: the browser reports every navigation here, and those to one of
 * `routes` are shown without loading the document again. All others, such as
 * /api or /docs, are left to the server. The browser keeps the history.
 *
 * In a browser without the API (before 2026) other pages load from the
 * server, which answers every path with the app.
 *
 * A service makes one, in a file of its own, and shows its pages with `Pages`:
 *
 *     export const router = new Router([
 *       { path: '/', load: () => import('./pages/Home.svelte') },
 *       { path: '/books/:id', load: () => import('./pages/Book.svelte') },
 *     ])
 */
export class Router<R extends Route = Route> {
  /** The first one that matches is shown. */
  readonly routes: readonly R[]
  #url = $state.raw(new URL(window.location.href))
  // Derived, so that a change of the query isn't a change of the path.
  #path = $derived(this.#url.pathname)
  #search = $derived(new URLSearchParams(this.#url.search))
  #page = $derived(this.find(this.#path))
  #guards = new Set<() => boolean>()
  /** Where each entry of the history was scrolled to when it was left. */
  #positions = new Map<string, number>()
  #loading = false

  constructor(routes: readonly R[]) {
    this.routes = routes
    if (navigation) navigation.addEventListener('navigate', (event) => this.#onNavigate(event as NavigateEvent))
    else window.addEventListener('popstate', this.#sync)
  }

  /** The page at the address, or undefined when there is none. */
  get page() { return this.#page }
  get path() { return this.#path }
  /** The query string with its "?", or ''. */
  get query() { return this.#url.search }
  /** The query's parameters. Copy them before changing any: `new URLSearchParams(router.search)`. */
  get search() { return this.#search }

  navigate(to: string, { replace = false } = {}) {
    const url = new URL(to, window.location.href)
    if (navigation) {
      const { committed, finished } = navigation.navigate(url.href, { history: replace ? 'replace' : 'auto' })
      // They fail when it is refused or another navigation takes over, which is fine.
      committed.catch(() => {})
      finished.catch(() => {})
    } else if (url.pathname !== window.location.pathname) window.location[replace ? 'replace' : 'assign'](url)
    else {
      window.history[replace ? 'replaceState' : 'pushState'](null, '', url)
      this.#sync()
    }
  }

  setSearch(params: URLSearchParams, options?: { replace?: boolean }) {
    const query = params.toString()
    this.navigate(this.path + (query ? `?${query}` : ''), options)
  }

  /** Leaves the app and loads a page from the server, without asking the guards. Once: asking again would start it over. */
  load(to: string) {
    if (this.#loading) return
    this.#loading = true
    if (!navigation) return window.location.assign(to)
    const { committed, finished } = navigation.navigate(new URL(to, window.location.href).href)
    committed.catch(() => {})
    // The document is gone when it succeeds.
    finished.catch(() => {}).finally(() => { this.#loading = false })
  }

  /**
   * Asks `mayLeave` before the page is left for another of the app's; false
   * stays. Returns what stops it. The browser only lets a page refuse Back
   * after the reader has done something on it.
   */
  guard(mayLeave: () => boolean) {
    this.#guards.add(mayLeave)
    return () => { this.#guards.delete(mayLeave) }
  }

  /** Which page is at a path, if any. */
  find(path: string): Found<R> | undefined {
    for (const route of this.routes) {
      const params = matchPath(route.path, path)
      if (params) return { route, params, key: route.path.replace(/:(\w+)(?!\w*\?)/g, (_, name) => encodeURIComponent(params[name])) }
    }
  }

  /** Loads a page's code ahead of time, such as when its link is hovered. The browser keeps what is loaded. */
  prefetch(path: string) { void this.find(path)?.route.load().catch(() => {}) }

  /** Reads the address again after the browser has changed it. */
  #sync = () => { this.#url = new URL(window.location.href) }

  #onNavigate(event: NavigateEvent) {
    const url = new URL(event.destination.url)
    const page = this.find(url.pathname)
    if (this.#loading || !event.canIntercept || event.hashChange || event.navigationType === 'reload' ||
      event.downloadRequest !== null || event.formData || !page) return
    const samePage = page.key === this.find(window.location.pathname)?.key
    if (!samePage && event.cancelable && ![...this.#guards].every((mayLeave) => mayLeave())) return event.preventDefault()

    const leaving = navigation?.currentEntry?.key
    if (leaving) this.#positions.set(leaving, window.scrollY)
    // Firefox doesn't go back to a position on a page whose content comes later, so that is done here.
    const back = event.navigationType === 'traverse' ? this.#positions.get(event.destination.key) : undefined
    // Another search or filter in the address, as somebody types: leave the page and its focus alone.
    const stay = samePage && event.navigationType === 'replace'
    event.intercept({
      scroll: stay || back !== undefined ? 'manual' : 'after-transition',
      focusReset: samePage ? 'manual' : 'after-transition',
      handler: async () => {
        this.#url = url
        // The browser scrolls once the page's code is there.
        await page.route.load().catch(() => {})
        await tick()
        if (back !== undefined) await scrollBack(back, event.signal)
      },
    })
  }
}

/** Scrolls to `top` once the page is long enough, unless the reader scrolls first or it takes over two seconds. */
function scrollBack(top: number, signal: AbortSignal) {
  const page = document.documentElement
  const reachable = () => page.scrollHeight - window.innerHeight >= top
  return new Promise<void>((resolve) => {
    const stop = new AbortController()
    const done = () => { stop.abort(); sizes.disconnect(); clearTimeout(limit); resolve() }
    const scroll = () => { window.scrollTo({ top, behavior: 'instant' }); done() }
    const sizes = new ResizeObserver(() => { if (reachable()) scroll() })
    const limit = setTimeout(scroll, 2000)
    for (const type of ['wheel', 'touchmove', 'keydown']) window.addEventListener(type, done, { signal: stop.signal, passive: true })
    signal.addEventListener('abort', done, { signal: stop.signal })
    // Tells the size at once, and then each change.
    sizes.observe(document.body)
  })
}

/** The parameters of `pattern` ("/books/:id/:tab?") in `path`, or null when it doesn't match. */
export function matchPath(pattern: string, path: string): Record<string, string> | null {
  const want = pattern.split('/').filter(Boolean)
  const have = path.split('/').filter(Boolean)
  if (have.length > want.length) return null
  const params: Record<string, string> = {}
  for (const [i, part] of want.entries()) {
    if (part.startsWith(':')) {
      const name = part.replace(/^:|\?$/g, '')
      if (have[i] === undefined) {
        if (part.endsWith('?')) continue
        return null
      }
      try { params[name] = decodeURIComponent(have[i]) } catch { params[name] = have[i] }
    } else if (part !== have[i]) return null
  }
  return params
}
