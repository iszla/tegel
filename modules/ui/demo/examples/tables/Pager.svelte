<script lang="ts">
  import Pager from '../../../browser/ui/Pager.svelte'

  let skip = $state(0)
</script>

<Pager total={1284} size={50} bind:skip />
