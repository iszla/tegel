// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:e83189424077dfce3c96d1999bdb0d126958c7443215f1b3c27858ddacf5697a
export type ToastTone = 'info' | 'ok' | 'warn' | 'bad'
export interface ToastAction { label: string; run: () => void }
export interface ToastMessage { id: number; tone: ToastTone; text: string; action?: ToastAction }

/** How long (ms) each stays. */
const STAYS: Record<ToastTone, number> = { ok: 4000, info: 5000, warn: 7000, bad: 9000 }

/** Short messages at the bottom of the window, at most three. `<Toaster />` shows them. */
class Toasts {
  list = $state.raw<ToastMessage[]>([])
  #next = 1
  #timers = new Map<number, ReturnType<typeof setTimeout>>()

  ok = (text: string, action?: ToastAction) => this.#add('ok', text, action)
  info = (text: string, action?: ToastAction) => this.#add('info', text, action)
  warn = (text: string, action?: ToastAction) => this.#add('warn', text, action)
  bad = (text: string, action?: ToastAction) => this.#add('bad', text, action)

  #add(tone: ToastTone, text: string, action?: ToastAction) {
    const message = { id: this.#next++, tone, text, action }
    for (const old of this.list.slice(0, -2)) this.dismiss(old.id)
    this.list = [...this.list, message]
    this.resume(message)
  }

  dismiss = (id: number) => {
    this.pause(id)
    this.list = this.list.filter((message) => message.id !== id)
  }

  /** Keeps one that somebody is reading. */
  pause = (id: number) => {
    clearTimeout(this.#timers.get(id))
    this.#timers.delete(id)
  }

  resume = (message: ToastMessage) => {
    this.pause(message.id)
    // One with something to press stays longer.
    this.#timers.set(message.id, setTimeout(() => this.dismiss(message.id), STAYS[message.tone] * (message.action ? 2 : 1)))
  }

  clear = () => this.list.forEach((message) => this.dismiss(message.id))
}

export const toast = new Toasts()
