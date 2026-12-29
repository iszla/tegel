<script lang="ts">
  import AppShell from '../browser/ui/AppShell.svelte'
  import Avatar from '../browser/ui/Avatar.svelte'
  import Card from '../browser/ui/Card.svelte'
  import Icon from '../browser/ui/Icon.svelte'
  import Menu from '../browser/ui/Menu.svelte'
  import MenuItem from '../browser/ui/MenuItem.svelte'
  import PageHead from '../browser/ui/PageHead.svelte'
  import SearchInput from '../browser/ui/SearchInput.svelte'

  const nav = new URLSearchParams(location.search).get('nav') === 'side' ? 'side' : 'top'
  // For the tests: what uses all of the window, the whole page or one thing on it.
  const full = new URLSearchParams(location.search).get('full')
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

{#snippet down()}<Icon name="down" />{/snippet}

<AppShell {nav} dock={pages.map((page) => ({ ...page, icon: 'menu' as const }))} version="1.2.0" home="/books" {path} groups={[{ items: pages.map((page) => ({ ...page, icon: 'menu' as const })) }]}>
  {#snippet brand()}aklat{/snippet}
  {#snippet switcher()}<Menu button={down} label="Another library" variant="ghost" small square><MenuItem checked>Home</MenuItem><MenuItem checked={false}>Summer house</MenuItem></Menu>{/snippet}
  {#snippet search()}<SearchInput label="Search books" onsearch={(next) => { text = next }} />{/snippet}
  {#snippet tools()}<Avatar name="Tove Jansson" alone />{/snippet}
  {#if full}
    <div class="ui-stack" data-full-width={full === 'page' || undefined}>
      <PageHead title="Books" sub="41 of them" />
      <div data-full-width={full === 'part' || undefined}><Card>A wide table</Card></div>
    </div>
  {:else}<PageHead title="Books" sub="41 of them" />{/if}
  {#each books as book (book)}<div style:margin-top="1rem"><Card>{book}</Card></div>{/each}
</AppShell>
