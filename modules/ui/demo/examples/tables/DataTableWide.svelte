<script lang="ts">
  import DataTable from '../../../browser/ui/DataTable.svelte'
  import type { Column } from '../../../browser/ui/DataTable.svelte'

  interface Edition { id: number; title: string; [column: string]: string | number }

  const more = ['Author', 'Series', 'Publisher', 'Language', 'Format', 'Narrator', 'Translator', 'File']
  const rows: Edition[] = Array.from({ length: 30 }, (_, i) => ({
    id: i + 1, title: `The long road, volume ${i + 1}`, Author: 'Åsa Berg', Series: 'The long road', Publisher: 'Example Press', Language: 'Swedish', Format: i % 3 ? 'EPUB' : 'M4B',
    Narrator: 'Ivy Lind', Translator: 'Tara Holm', File: `/books/Åsa Berg/The long road ${i + 1}`,
  }))
  const columns: Column<Edition>[] = [
    { key: 'title', label: 'Title', always: true, width: 16 },
    ...more.map((key) => ({ key, label: key, width: key === 'File' ? 20 : 11 })),
  ]
  let selected = $state<(string | number)[]>([])
</script>

<DataTable label="Editions" {rows} {columns} key={(edition) => edition.id} sort={{ by: 'title', desc: false }} wide choose selectable bind:selected href={() => '/content'} />
