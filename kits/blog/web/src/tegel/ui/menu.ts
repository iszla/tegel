// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:7a728cb0e6a53b26b6f80653bb5a928b1fa281b516299c9d6e6ae7b7c7451c9c
import { getContext, setContext } from 'svelte'

const KEY = Symbol('tegel-menu')

export const provideMenu = (close: () => void) => setContext(KEY, close)
/** Closes the menu around a component. */
export const useMenu = () => getContext<(() => void) | undefined>(KEY) ?? (() => {})
