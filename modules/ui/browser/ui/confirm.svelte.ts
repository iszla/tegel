export interface Question {
  title: string
  text?: string
  /** What the button that says yes does: "Delete", not "OK". */
  action?: string
  danger?: boolean
}

class Questions {
  asked = $state.raw<Question>()
  #answer?: (yes: boolean) => void

  ask = (question: Question) => {
    this.answer(false)
    this.asked = question
    return new Promise<boolean>((resolve) => { this.#answer = resolve })
  }

  answer = (yes: boolean) => {
    this.asked = undefined
    this.#answer?.(yes)
    this.#answer = undefined
  }
}
export const questions = new Questions()

/** Asks before something happens: `if (await confirm({ title: 'Delete the list?', action: 'Delete', danger: true })) …`. `<Confirm />` shows it. */
export const confirm = questions.ask
