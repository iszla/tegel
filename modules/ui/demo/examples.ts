import type { Component } from 'svelte'

export interface Example {
  name: string
  page: string
  /** From the component's own comment. */
  about: string
  code: string
  component: Component
}

export const pages = [
  { id: 'actions', href: '/', label: 'Actions', sub: 'Things to press.' },
  { id: 'forms', href: '/forms', label: 'Forms', sub: 'Things to fill in.' },
  { id: 'overlays', href: '/overlays', label: 'Overlays', sub: 'Things that come up over the page.' },
  { id: 'messages', href: '/messages', label: 'Messages', sub: 'What happens, what went wrong and what isn’t there.' },
  { id: 'content', href: '/content', label: 'Content', sub: 'What pages are made of.' },
  { id: 'tables', href: '/tables', label: 'Tables and lists', sub: 'Many things of the same kind.' },
  { id: 'charts', href: '/charts', label: 'Charts', sub: 'Amounts, in the theme’s chart colours.' },
  { id: 'frame', href: '/frame', label: 'Frame', sub: 'What is around the pages.' },
]

const components = import.meta.glob<Component>('./examples/*/*.svelte', { import: 'default', eager: true })
const codes = import.meta.glob<string>('./examples/*/*.svelte', { query: '?raw', import: 'default', eager: true })
const sources = import.meta.glob<string>('../browser/ui/*.svelte', { query: '?raw', import: 'default', eager: true })

export const about = (source = '') => /@component\s+([\s\S]*?)\s*-->/.exec(source)?.[1].replace(/\s+/g, ' ').replaceAll('`', '') ?? ''

export const examples: Example[] = Object.entries(components).map(([file, component]) => {
  const [, page, name] = /examples\/(.*)\/(.*)\.svelte/.exec(file)!
  return { name, page, component, code: codes[file].replaceAll('../../../browser/ui/', './tegel/ui/').trim(), about: about(sources[`../browser/ui/${name}.svelte`]) }
})
