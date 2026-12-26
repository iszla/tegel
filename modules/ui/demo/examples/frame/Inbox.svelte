<script lang="ts">
  import Inbox, { type Note } from '../../../browser/ui/Inbox.svelte'

  let notes = $state.raw<Note[]>([
    { id: '1', title: 'Send the invoice', text: 'Task given to you · Tove · today', href: '/tables', unread: true },
    { id: '2', title: 'Call the printer', text: 'Follow-up due · yesterday', icon: 'warn' },
  ])
  const read = (which: (note: Note) => boolean) => { notes = notes.map((note) => (which(note) ? { ...note, unread: false } : note)) }
</script>

<Inbox {notes} unread={notes.filter((note) => note.unread).length} onpick={({ id }) => read((note) => note.id === id)} onreadall={() => read(() => true)} />
