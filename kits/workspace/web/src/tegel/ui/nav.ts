// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:e9a7e9a39753b2ad108ccb5e8903ea2e41f07c441206f8c1f83a26c49a132a5d
import type { Component } from 'svelte'
import type { IconName } from './Icon.svelte'

export interface NavItem { href: string; label: string; icon?: IconName | Component<any>; count?: number; /** What the count is, for its hint and for who can't see it: "2 problems". */ about?: string; /** "bad" for a count of things that went wrong. */ tone?: 'bad'; /** Not current on the pages below it, such as a first page that all others are below. */ exact?: boolean }
export interface NavGroup { label?: string; items: NavItem[] }

/** The item whose address is `path`, or the nearest above it: "/books/5" is under "/books". */
export function currentItem(groups: NavGroup[], path: string) {
  const address = (href: string) => href.split(/[?#]/)[0]
  path = address(path)
  let best: NavItem | undefined
  for (const { items } of groups) {
    for (const item of items) {
      const at = address(item.href)
      const under = path === at || (at !== '/' && !item.exact && path.startsWith(`${at.replace(/\/$/, '')}/`))
      if (under && (!best || at.length > best.href.length)) best = item
    }
  }
  return best
}
