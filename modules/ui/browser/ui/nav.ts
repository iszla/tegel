import type { Component } from 'svelte'
import type { IconName } from './Icon.svelte'

export interface NavItem { href: string; label: string; icon?: IconName | Component<any>; count?: number }
export interface NavGroup { label?: string; items: NavItem[] }

/** The item whose address is `path`, or the nearest above it: "/books/5" is under "/books". */
export function currentItem(groups: NavGroup[], path: string) {
  let best: NavItem | undefined
  for (const { items } of groups) {
    for (const item of items) {
      const at = item.href.split(/[?#]/)[0]
      const under = path === at || (at !== '/' && path.startsWith(`${at.replace(/\/$/, '')}/`))
      if (under && (!best || at.length > best.href.length)) best = item
    }
  }
  return best
}
