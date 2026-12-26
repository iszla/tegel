<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:02e8bdb837d8c3ef21d4d2d7898e1d712d4db9f3f86cceae568941618439f0c2 -->
<!--
@component
Chooses a folder on the server, from `root` and down. The service tells which
folders there are: `folders` gets a path and gives the full paths of the
folders in it, or null for none as Go's empty lists may be.
-->
<script lang="ts">
  import Button from './Button.svelte'
  import Dialog from './Dialog.svelte'
  import Failure from './Failure.svelte'
  import { Load } from './load.svelte'
  import SearchInput from './SearchInput.svelte'
  import { language } from './words.svelte'

  let { open = $bindable(false), title, root = '/', start, folders, onpick, onclose }: {
    open?: boolean
    title: string
    /** Can't be chosen itself. */
    root?: string
    /** Where to begin, such as in the folder chosen last time. */
    start?: string
    folders: (path: string) => Promise<string[] | null>
    onpick: (path: string) => void
    onclose?: () => void
  } = $props()

  const top = $derived(root.replace(/\/+$/, ''))
  let moved = $state<string>()
  const at = $derived(moved ?? (start?.startsWith(`${top}/`) ? start.replace(/\/+$/, '') : root))
  const below = $derived(at.slice(top.length).split('/').filter(Boolean))
  let filter = $state('')
  let search = $state<HTMLInputElement>()

  const listing = new Load(async () => {
    const path = at
    return open ? { path, all: await folders(path) ?? [] } : undefined
  })
  // Not those of the folder before.
  const all = $derived(listing.data?.path === at ? listing.data.all : undefined)
  const shown = $derived((all ?? []).filter((path) => last(path).toLowerCase().includes(filter.trim().toLowerCase())))

  // It begins again each time it opens.
  $effect(() => { if (!open) { moved = undefined; filter = '' } })

  const last = (path: string) => path.slice(path.lastIndexOf('/') + 1)
  function go(path: string) {
    moved = path
    filter = ''
    search?.focus() // the button that was pressed goes away
  }
</script>

<Dialog bind:open {title} {onclose}>
  <nav class="ui-folder-path" aria-label={language.t.folder}>
    <Button small variant="ghost" disabled={!below.length} onclick={() => go(root)}>{root}</Button>
    {#each below as name, i (i)}
      {#if i > 0 || top}<span class="ui-muted" aria-hidden="true">/</span>{/if}
      <Button small variant="ghost" disabled={i === below.length - 1} onclick={() => go(`${top}/${below.slice(0, i + 1).join('/')}`)}>{name}</Button>
    {/each}
  </nav>
  <!-- Enter would send a form that this stands in. -->
  <SearchInput bind:element={search} bind:value={filter} autofocus label={language.t.filterFolders} placeholder={language.t.filterFolders} onkeydown={(event) => { if (event.key === 'Enter') event.preventDefault() }} />
  <Failure text={listing.error} />
  <ul class="ui-dialog-list ui-folder-list">
    {#each shown as path (path)}<li><Button variant="ghost" onclick={() => go(path)}>{last(path)}</Button></li>{/each}
    {#if all && !shown.length}<li class="ui-muted">{filter ? language.t.noFolderLike(filter) : language.t.noFolders}</li>{/if}
  </ul>
  {#snippet foot(close)}
    <Button onclick={close}>{language.t.cancel}</Button>
    <Button variant="primary" disabled={!below.length} onclick={() => { const path = at; close(); onpick(path) }}>{below.length ? language.t.choose(last(at)) : language.t.openToChoose}</Button>
  {/snippet}
</Dialog>
