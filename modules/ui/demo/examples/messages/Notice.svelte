<script lang="ts">
  import Notice from '../../../browser/ui/Notice.svelte'

  let shown = $state(true)
</script>

<div class="ui-stack">
  <Notice>The library is scanned every night.</Notice>
  <Notice tone="ok" title="All done">41 books were added.</Notice>
  <Notice tone="warn" title="Almost full">There are 2 GB left on the disk.</Notice>
  {#if shown}<Notice tone="bad" title="Not saved" onclose={() => { shown = false }}>The file is open in another program. This one can be taken away.</Notice>{/if}
</div>
