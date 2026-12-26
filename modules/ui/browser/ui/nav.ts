import type { Component } from 'svelte'
import type { IconName } from './Icon.svelte'

export interface NavItem { href: string; label: string; icon?: IconName | Component<any>; count?: number; /** What the count is, for its hint and for who can't see it: "2 problems". */ about?: string; /** "bad" for a count of things that went wrong. */ tone?: 'bad' }
export interface NavGroup { label?: string; items: NavItem[] }

/** The item whose address is `path`, or the nearest above it: "/books/5" is under "/books". */
export function currentItem(groups: NavGroup[], path: string) {
  // "#/books" is an address in a service whose pages are all behind the #.
  const address = (href: string) => (href.startsWith('#/') ? href.slice(1) : href).split(/[?#]/)[0]
  path = address(path)
  let best: NavItem | undefined
  for (const { items } of groups) {
    for (const item of items) {
      const at = address(item.href)
      const under = path === at || (at !== '/' && path.startsWith(`${at.replace(/\/$/, '')}/`))
      if (under && (!best || at.length > best.href.length)) best = item
    }
  }
  return best
}
