<script lang="ts">
  import SortableList from '../../../browser/ui/SortableList.svelte'

  let items = $state(['A Wizard of Earthsea', 'The Tombs of Atuan', 'The Farthest Shore', 'Tehanu', 'Tales from Earthsea'])
</script>

<SortableList {items} key={(item) => item} name={(item) => item} onreorder={(next) => { items = next }}>
  {#snippet children(item)}{item}{/snippet}
</SortableList>
