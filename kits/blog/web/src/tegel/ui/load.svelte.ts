// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:6022b270793824787fcf0b199837f1999184b611a02d4b67832d7888457a3be4
const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

/**
 * Fetches at once, and again when something that `fetch` reads before its
 * first await changes. An older answer never replaces a newer one. Make it
 * while a component starts.
 */
export class Load<T> {
  data = $state.raw<T>()
  error = $state<string>()
  loading = $state(true)
  #fetch: () => Promise<T>
  #asked = 0

  constructor(fetch: () => Promise<T>) {
    this.#fetch = fetch
    $effect(() => {
      void this.reload()
      return () => { this.#asked++ }
    })
  }

  reload = async () => {
    const ask = ++this.#asked
    this.loading = true
    try {
      const data = await this.#fetch()
      if (ask !== this.#asked) return
      this.data = data
      this.error = undefined
    } catch (e) {
      if (ask === this.#asked) this.error = message(e)
    } finally {
      if (ask === this.#asked) this.loading = false
    }
  }
}

/** Runs what a click asks for, once at a time, and keeps its error for the page to show. */
export class Action {
  busy = $state(false)
  error = $state<string>()

  /** Tells whether it worked. */
  run = async (what: () => unknown) => {
    if (this.busy) return false
    this.busy = true
    this.error = undefined
    try {
      await what()
      return true
    } catch (e) {
      this.error = message(e)
      return false
    } finally {
      this.busy = false
    }
  }
}

/** The time, moving on every so often (ms): for texts such as "2 min ago". Make it while a component starts. */
export class Clock {
  now = $state(Date.now())

  constructor(every = 5000) {
    $effect(() => {
      const timer = setInterval(() => { this.now = Date.now() }, every)
      return () => clearInterval(timer)
    })
  }
}
