// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:2a722caa8090048bfe2ee997855d2092333d7a456db04a79c571e7741f2cd389
function typing(target: EventTarget | null) {
  const element = target as HTMLElement | null
  return !!element && (element.isContentEditable || element.matches?.('input:not([type="checkbox"]), textarea, select'))
}

/**
 * Keys for the whole page: `<svelte:window onkeydown={shortcuts({ 'mod+k': search, '/': search, 'g h': home })} />`.
 * "mod" is Ctrl, or Cmd on a Mac; "g h" is one key after the other. None works
 * while a dialog is open (a `Panel` beside the page isn't one), and only those
 * with "mod" while somebody types.
 */
export function shortcuts(keys: Record<string, () => void>) {
  let first = ''
  let at = 0
  return (event: KeyboardEvent) => {
    if (event.defaultPrevented || event.isComposing || event.repeat || event.altKey || document.querySelector('dialog[open]:not(.ui-panel)')) return
    const mod = event.ctrlKey || event.metaKey
    if (!mod && typing(event.target)) return
    const key = (mod ? 'mod+' : '') + (event.key.length === 1 ? event.key.toLowerCase() : event.key)
    const pair = first && Date.now() - at < 1200 ? `${first} ${key}` : ''
    first = ''
    const run = keys[pair] ?? keys[key]
    if (run) {
      event.preventDefault()
      run()
    } else if (Object.keys(keys).some((known) => known.startsWith(`${key} `))) {
      first = key
      at = Date.now()
    }
  }
}
