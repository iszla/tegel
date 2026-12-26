import { Router } from '../browser/ui/router.svelte'
import { pages } from './examples'

export const router = new Router(pages.map(({ href }) => ({ path: href, load: () => import('./Examples.svelte') })))
