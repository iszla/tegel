// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:08b85466720ad9ac4cd52813a86c281ae951876cdbc999ca248145a6a8f6f133
/**
 * For tests: the browser's Navigation API as far as the router uses it, which
 * jsdom doesn't have. It reports clicks on links, navigate() and back/forward,
 * and changes the address unless the app refuses. Import it in the tests'
 * setup file, before anything that imports the service's router.
 */
type Entry = { key: string; url: string }

class NavigationStub extends EventTarget {
  #keys = 0
  currentEntry: Entry = this.#entry(window.location.href)
  /** What was left to the browser: addresses it would have loaded from the server. */
  left: string[] = []

  constructor() {
    super()
    window.history.replaceState({ entry: this.currentEntry }, '')
    window.addEventListener('popstate', () => {
      const entry: Entry = window.history.state?.entry ?? this.#entry(window.location.href)
      this.#go(entry, 'traverse')
    })
    window.addEventListener('click', (event) => {
      const link = (event.target as Element | null)?.closest?.('a[href]') as HTMLAnchorElement | null
      if (!link || event.defaultPrevented || event.button !== 0) return
      event.preventDefault()
      if (event.ctrlKey || event.metaKey || (link.target && link.target !== '_self')) { this.left.push(link.href); return }
      this.navigate(link.href, { download: link.hasAttribute('download') ? link.download : null })
    })
  }

  #entry(url: string): Entry { return { key: `k${++this.#keys}`, url } }

  navigate(to: string, { history = 'auto', download = null }: { history?: string; download?: string | null } = {}) {
    const url = new URL(to, window.location.href).href
    const type = history === 'replace' || (history === 'auto' && url === window.location.href) ? 'replace' : 'push'
    const done = this.#go(this.#entry(url), type, download)
    return { committed: done, finished: done }
  }

  async #go(entry: Entry, navigationType: string, downloadRequest: string | null = null) {
    const from = new URL(window.location.href)
    const url = new URL(entry.url)
    let handler: (() => Promise<void> | void) | undefined
    const event = Object.assign(new Event('navigate', { cancelable: true }), {
      navigationType, downloadRequest, formData: null, signal: new AbortController().signal,
      destination: entry, canIntercept: url.origin === window.location.origin,
      hashChange: !!url.hash && from.pathname + from.search === url.pathname + url.search,
      intercept: (options: { handler?: () => Promise<void> | void }) => { handler = options.handler ?? (() => {}) },
    })
    if (!this.dispatchEvent(event)) return
    if (!handler) { this.left.push(url.href); return }
    this.currentEntry = entry
    if (navigationType !== 'traverse') window.history[navigationType === 'replace' ? 'replaceState' : 'pushState']({ entry }, '', url)
    await handler()
  }
}

export const navigation = new NavigationStub()
Object.defineProperty(window, 'navigation', { value: navigation, configurable: true })
