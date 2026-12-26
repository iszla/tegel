import { readdirSync, readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'

const css = readFileSync('browser/ui/tegel.css', 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')
const components = readdirSync('browser/ui').filter((file) => file.endsWith('.svelte'))
const COLOUR = /#[0-9a-f]{3,8}\b|\b(rgb|rgba|hsl|hsla|oklch|oklab|lab|lch)\(|(?<![-\w])(white|black|red|green|blue|gr[ae]y|orange|yellow|purple)(?![-\w])/i

describe('tegel.css', () => {
  it('has every colour in a variable of the theme', () => {
    const fixed = css.split('\n').filter((line) => !/^\s*--(?!ui-)[\w-]+:/.test(line) && COLOUR.test(line.replaceAll('in oklab', '')))
    expect(fixed).toEqual([])
  })
  it('names every class ui-…', () => {
    const selectors = css.replace(/\{[^{}]*\}/g, '{}').replace(/"[^"]*"/g, '')
    const names = [...selectors.matchAll(/\.([a-zA-Z][\w-]*)/g)].map((match) => match[1])
    expect(names.length).toBeGreaterThan(100)
    expect(names.filter((name) => !name.startsWith('ui-'))).toEqual([])
  })
  it('is in a layer, so that a service’s own CSS wins', () => {
    expect(css.trim()).toMatch(/^@layer ui \{/)
    let depth = 0
    const ends = [...css.trim()].flatMap((c, i) => { depth += c === '{' ? 1 : c === '}' ? -1 : 0; return c === '}' && depth === 0 ? [i] : [] })
    expect(ends).toEqual([css.trim().length - 1])
  })
  it('uses no variable that it doesn’t have', () => {
    const known = new Set([...css.matchAll(/(--[\w-]+):/g)].map((match) => match[1]))
    const all = css + components.map((file) => readFileSync(`browser/ui/${file}`, 'utf8')).join('\n')
    // Set by a component or a service, with a value here for when they aren't.
    const used = [...all.matchAll(/var\((--[\w-]+)(,)?/g)].filter((match) => !match[2]).map((match) => match[1]).filter((name) => name !== '--chart-')
    expect([...new Set(used)].filter((name) => !known.has(name) && !['--ui-hue', '--ui-series'].includes(name))).toEqual([])
  })
})

describe('the components', () => {
  it('have no colours or styles of their own', () => {
    for (const file of components) {
      const code = readFileSync(`browser/ui/${file}`, 'utf8')
      expect(code, file).not.toMatch(/<style/)
      expect(code.replace(/href="#|`#|'#/g, ''), file).not.toMatch(/#[0-9a-f]{6}\b|\b(rgb|hsl|oklch)\(/i)
    }
  })
  it('use only classes that tegel.css has', () => {
    for (const file of components) {
      for (const [name] of readFileSync(`browser/ui/${file}`, 'utf8').matchAll(/(?<![-\w$])ui-[a-z][\w-]*(?![-\w{$])/g)) {
        if (name.endsWith('-')) continue
        expect(css, `${name} in ${file}`).toContain(`.${name}`)
      }
    }
  })
  it('each say what they are, and have an example', () => {
    const examples = readdirSync('demo/examples', { recursive: true }).map((file) => String(file).split('/').pop())
    // Parts of another component's example. Pages shows the demo's own pages.
    const parts = ['Fact.svelte', 'ListItem.svelte', 'MenuItem.svelte', 'Nav.svelte', 'Pages.svelte', 'TimelineItem.svelte']
    for (const file of components) {
      expect(readFileSync(`browser/ui/${file}`, 'utf8'), file).toContain('@component')
      if (!parts.includes(file)) expect(examples, file).toContain(file)
    }
  })
})
