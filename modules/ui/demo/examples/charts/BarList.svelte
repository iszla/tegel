<script lang="ts">
  import BarList from '../../../browser/ui/BarList.svelte'
</script>

<BarList label="Most read authors" items={[
  { name: 'Terry Pratchett', value: 41, href: '/tables', note: '3 of them this month' },
  { name: 'Ursula K. Le Guin', value: 23, href: '/tables' },
  { name: 'Octavia E. Butler', value: 15 },
  { name: 'Tove Jansson', value: 13 },
  { name: 'Nobody', value: 0 },
]} format={(value, { name }) => (value ? `${value} books` : `none by ${name.toLowerCase()}`)} />
