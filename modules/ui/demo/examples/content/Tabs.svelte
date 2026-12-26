<script lang="ts">
  import Tabs from '../../../browser/ui/Tabs.svelte'

  let tab = $state('about')
</script>

<div class="ui-stack">
  <Tabs label="Book" bind:value={tab} items={[{ value: 'about', label: 'About' }, { value: 'notes', label: 'Notes', count: 3 }, { value: 'files', label: 'Files' }]}>
    {#snippet children(tab)}<p style:padding-top="1rem">This is “{tab}”. The arrow keys go between the tabs.</p>{/snippet}
  </Tabs>
  <Tabs label="Pages" value="content" items={[{ value: 'content', label: 'These are links', href: '/content' }, { value: 'tables', label: 'To another page', href: '/tables' }]} />
</div>
