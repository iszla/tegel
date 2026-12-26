<script lang="ts">
  import Button from '../../../browser/ui/Button.svelte'
  import Fact from '../../../browser/ui/Fact.svelte'
  import Facts from '../../../browser/ui/Facts.svelte'
  import List from '../../../browser/ui/List.svelte'
  import ListItem from '../../../browser/ui/ListItem.svelte'
  import Panel from '../../../browser/ui/Panel.svelte'

  const books = [{ title: 'Emma', author: 'Jane Austen', year: 1815 }, { title: 'Dracula', author: 'Bram Stoker', year: 1897 }]
  let shown = $state.raw<(typeof books)[number]>()
</script>

<List label="Books at the side">
  {#each books as book (book.title)}<ListItem title={book.title} sub={book.author} onclick={() => { shown = book }} />{/each}
</List>

{#if shown}
  <Panel title={shown.title} onclose={() => { shown = undefined }}>
    {#snippet head()}<Button small>Read</Button>{/snippet}
    <h2>{shown.title}</h2>
    <Facts><Fact label="Author">{shown.author}</Fact><Fact label="Year">{shown.year}</Fact></Facts>
  </Panel>
{/if}
