import { getContext, setContext } from 'svelte'

const KEY = Symbol('tegel-menu')

export const provideMenu = (close: () => void) => setContext(KEY, close)
/** Closes the menu around a component. */
export const useMenu = () => getContext<(() => void) | undefined>(KEY) ?? (() => {})
