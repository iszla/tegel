<script lang="ts">
  import SearchButton from '../../../browser/ui/SearchButton.svelte'
  import SearchPalette from '../../../browser/ui/SearchPalette.svelte'

  let open = $state(false)
  const pages = [{ label: 'Forms', href: '/forms' }, { label: 'Tables and lists', href: '/tables' }]
</script>

<SearchButton label="Go to a page" keys="" onclick={() => { open = true }} />
<SearchPalette bind:open label="Go to a page" search={(text) => pages.filter(({ label }) => label.toLowerCase().includes(text.toLowerCase()))} />
