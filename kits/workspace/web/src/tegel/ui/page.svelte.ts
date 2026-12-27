// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:c8f1c54f6e62184a36877f0ade83d8d31c97f995f20f22b3f94bc100b11ac5c1
/** Titles the browser tab "page · app". Every page calls it while it starts, so no title outlives its page. */
export function pageTitle(app: string, page: () => string | undefined) {
  $effect(() => {
    const title = page()
    document.title = title ? `${title} · ${app}` : app
  })
}

export type ThemeChoice = 'system' | 'light' | 'dark'

/** Light or dark: what the reader chose, kept in this browser, or else what the system says. */
class Theme {
  choice = $state<ThemeChoice>('system')

  constructor() {
    try {
      const saved = localStorage.getItem('theme')
      if (saved === 'light' || saved === 'dark') this.set(saved)
    } catch { /* storage is turned off */ }
  }

  set(choice: ThemeChoice) {
    this.choice = choice
    const page = document.documentElement
    if (choice === 'system') delete page.dataset.theme
    else page.dataset.theme = choice
    try {
      if (choice === 'system') localStorage.removeItem('theme')
      else localStorage.setItem('theme', choice)
    } catch { /* storage is turned off */ }
  }
}

export const theme = new Theme()
