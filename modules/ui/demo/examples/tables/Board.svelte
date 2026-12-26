<script lang="ts">
  import Board from '../../../browser/ui/Board.svelte'
  import Choice from '../../../browser/ui/Choice.svelte'
  import { toast } from '../../../browser/ui/toast.svelte'

  let books = $state.raw([
    { id: 'a', title: 'Emma', author: 'Jane Austen', stage: 'wanted' },
    { id: 'b', title: 'Persuasion', author: 'Jane Austen', stage: 'reading' },
    { id: 'c', title: 'Dracula', author: 'Bram Stoker', stage: 'reading' },
  ])
  let rows = $state('')
  let folded = $state.raw<string[]>([])
  const authors = ['Jane Austen', 'Bram Stoker'].map((name) => ({ id: name, name }))

  function onmove(book: (typeof books)[number], stage: string) {
    if (stage === 'given') { books = books.filter((other) => other !== book); toast.ok(`${book.title} was given away`) }
    else books = books.map((other) => (other === book ? { ...book, stage } : other))
  }
</script>

<Choice label="Rows" value={rows} onchange={(value) => { rows = value }} options={[{ value: '', label: 'No rows' }, { value: 'author', label: 'By author' }]} />
<Board label="Books by how far you are" items={books} key={(book) => book.id} column={(book) => book.stage} href={(book) => `#${book.id}`} {onmove}
  columns={[{ id: 'wanted', name: 'Wanted', note: '2 weeks' }, { id: 'reading', name: 'Reading' }, { id: 'read', name: 'Read' }, { id: 'lost', name: 'Lost', fixed: true }]}
  groups={rows ? authors : undefined} group={(book) => book.author} {folded} onfold={(next) => { folded = next }} lit={(book) => book.id === 'c'}
  zones={[{ id: 'given', name: 'Give away', icon: 'ok', tone: 'ok', note: '3 this year' }]}>
  {#snippet children(book)}<b>{book.title}</b><span class="ui-muted">{book.author}</span>{/snippet}
</Board>
