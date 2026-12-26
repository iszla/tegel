<script lang="ts">
  import Button from '../../../browser/ui/Button.svelte'
  import SearchPalette from '../../../browser/ui/SearchPalette.svelte'
  import type { Hit } from '../../../browser/ui/SearchPalette.svelte'
  import { toast } from '../../../browser/ui/toast.svelte'

  let open = $state(false)

  async function search(text: string): Promise<Hit[]> {
    await new Promise((done) => setTimeout(done, 200))
    const all: Hit[] = [
      { group: 'Books', label: 'Dune', hint: 'Frank Herbert', href: '/tables' },
      { group: 'Books', label: 'Kindred', hint: 'Octavia E. Butler', href: '/tables' },
      { group: 'Books', label: 'The left hand of darkness', hint: 'Audiobook · Ursula K. Le Guin · Hainish Cycle #4', href: '/tables' },
      { group: 'Authors', label: 'Tove Jansson', hint: '13 books', href: '/content' },
      { group: 'Do', label: 'Scan the library', icon: 'search', run: () => toast.ok('Scanning') },
    ]
    return all.filter(({ label }) => label.toLowerCase().includes(text.toLowerCase()))
  }
</script>

<Button onclick={() => { open = true }}>Search everything</Button>
<SearchPalette bind:open {search} />
