<script lang="ts">
  import FileDrop from '../../../browser/ui/FileDrop.svelte'

  let names = $state<string[]>([])
</script>

<div class="ui-stack">
  <FileDrop multiple accept=".epub,.cbz" max={50_000_000} help="EPUB or CBZ, at most 50 MB each." onfiles={(files) => { names = files.map((file) => file.name) }} />
  {#if names.length}<p>Got {names.join(', ')}</p>{/if}
</div>
