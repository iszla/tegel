<script lang="ts">
  import AppShell from '../browser/ui/AppShell.svelte'
  import Avatar from '../browser/ui/Avatar.svelte'
  import Card from '../browser/ui/Card.svelte'
  import PageHead from '../browser/ui/PageHead.svelte'
  import SearchInput from '../browser/ui/SearchInput.svelte'

  const nav = new URLSearchParams(location.search).get('nav') === 'side' ? 'side' : 'top'
  let text = $state('')
  const books = $derived(Array.from({ length: 12 }, (_, i) => `Book ${i + 1}`).filter((book) => book.toLowerCase().includes(text.toLowerCase())))
  let path = $state('/books')
  // There are no such pages.
  window.addEventListener('click', (event) => {
    const link = (event.target as Element).closest('a')
    if (!link) return
    event.preventDefault()
    path = link.pathname
  })
  const pages = [{ href: '/books', label: 'Books', count: 41 }, { href: '/authors', label: 'Authors' }, { href: '/lists', label: 'Lists', count: 2, tone: 'bad' as const, about: '2 lists with problems' }]
</script>

<AppShell {nav} home="/books" {path} groups={[{ items: pages.map((page) => ({ ...page, icon: 'menu' as const })) }]}>
  {#snippet brand()}aklat{/snippet}
  {#snippet search()}<SearchInput label="Search books" onsearch={(next) => { text = next }} />{/snippet}
  {#snippet tools()}<Avatar name="Tove Jansson" alone />{/snippet}
  {#snippet foot()}Version 1.2.0{/snippet}
  <PageHead title="Books" sub="41 of them" />
  {#each books as book (book)}<div style:margin-top="1rem"><Card>{book}</Card></div>{/each}
</AppShell>
