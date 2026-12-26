<script lang="ts">
  import BulkBar from '../../../browser/ui/BulkBar.svelte'
  import Button from '../../../browser/ui/Button.svelte'
  import DataTable from '../../../browser/ui/DataTable.svelte'
  import Tag from '../../../browser/ui/Tag.svelte'
  import type { Column, Sort } from '../../../browser/ui/DataTable.svelte'
  import { toast } from '../../../browser/ui/toast.svelte'
  import { language } from '../../../browser/ui/words.svelte'

  interface Book { id: number; title: string; author: string; pages: number; added: Date; read: boolean }

  const titles = ['Dune', 'Emma', 'Ösp', 'Kindred', 'Aniara', 'Beloved', 'Momo', 'Ulysses', 'Persuasion', 'Hyperion', 'Neuromancer', 'Middlemarch']
  const authors = ['Frank Herbert', 'Jane Austen', 'Åsa Berg', 'Octavia E. Butler', 'Harry Martinson', 'Toni Morrison', 'Michael Ende', 'James Joyce', 'Jane Austen', 'Dan Simmons', 'William Gibson', 'George Eliot']
  const rows: Book[] = titles.map((title, i) => ({ id: i + 1, title, author: authors[i], pages: 180 + ((i * 397) % 1100), added: new Date(2026, (i * 5) % 12, 1 + i), read: i % 3 === 0 }))

  const columns: Column<Book>[] = $derived([
    { key: 'title', label: 'Title', always: true },
    { key: 'author', label: 'Author' },
    { key: 'read', label: 'State', cell: state },
    { key: 'added', label: 'Added' },
    { key: 'pages', label: 'Pages', end: true, desc: true, text: (book) => `${language.number(book.pages)} p.` },
    { key: 'open', label: 'Actions', bare: true, always: true, end: true, cell: actions },
  ])

  let sort = $state<Sort | undefined>({ by: 'title', desc: false })
  const hiddenFirst = ['added']
  let hidden = $state(hiddenFirst)
  let selected = $state<(string | number)[]>([])
</script>

<DataTable label="Books" {rows} {columns} key={(book) => book.id} bind:sort choose bind:hidden {hiddenFirst} selectable bind:selected {more} size={8} />
<BulkBar count={selected.length} onclear={() => { selected = [] }}>
  <Button small onclick={() => toast.ok(`Marked ${selected.length} as read`)}>Mark as read</Button>
</BulkBar>

{#snippet state(book: Book)}<Tag dot text={book.read ? 'Read' : 'Unread'} tone={book.read ? 'ok' : 'plain'} />{/snippet}
{#snippet actions(book: Book)}<Button small aria-label="Lend {book.title}" onclick={() => toast.ok(`Lent ${book.title}`)}>Lend</Button>{/snippet}
{#snippet more(book: Book)}<p>{book.title} was added {book.added.toLocaleDateString(language.locale)}, and has {book.pages} pages.</p>{/snippet}
