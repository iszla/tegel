// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:d60e9ce5c4f00bb15e11057ab0ba342902b31d20d1610ce3e0631bbb0a0c8729
import { language } from './words.svelte'

export interface Credentials { username: string; password: string }

/** Signs in with tegel's `auth/local`. Fails with a text for the reader. */
export async function signIn(who: Credentials, path = '/auth/login') {
  const { t } = language
  let answer: Response
  try {
    answer = await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(who) })
  } catch {
    throw new Error(t.unreachable)
  }
  if (answer.ok) return
  throw new Error(answer.status === 401 ? t.wrongSignIn : answer.status === 429 ? t.tooManyTries : t.signInFailed(answer.status))
}
