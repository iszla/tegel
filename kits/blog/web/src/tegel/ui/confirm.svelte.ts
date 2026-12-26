// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:132896bb4d977d8b106bc5709a369ef13ba5c62ec631e54ca8f9b2370b4b686d
import { language } from './words.svelte'

export interface Question {
  title: string
  text?: string
  /** What the button that says yes does: "Delete", not "OK". */
  action?: string
  danger?: boolean
}
export interface Answer<T> { value: T; label: string; variant?: 'plain' | 'primary' | 'danger' }
export interface Choice<T> { title: string; text?: string; answers: Answer<T>[] }

class Questions {
  asked = $state.raw<Choice<unknown>>()
  #answer?: (value: unknown) => void

  ask = <T>(question: Choice<T>) => {
    this.answer(undefined)
    this.asked = question
    return new Promise<T | undefined>((resolve) => { this.#answer = resolve as (value: unknown) => void })
  }

  answer = (value: unknown) => {
    this.asked = undefined
    this.#answer?.(value)
    this.#answer = undefined
  }
}
export const questions = new Questions()

/** Asks a question with several answers, and gives undefined when it is closed. `<Confirm />` shows it. */
export const choose = questions.ask

/** Asks before something happens: `if (await confirm({ title: 'Delete the list?', action: 'Delete', danger: true })) …`. `<Confirm />` shows it. */
export const confirm = async ({ title, text, action, danger }: Question) =>
  (await choose({ title, text, answers: [{ value: true, label: action ?? language.t.ok, variant: danger ? 'danger' : 'primary' }] })) === true
