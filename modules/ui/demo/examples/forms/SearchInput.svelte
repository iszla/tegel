<script lang="ts">
  import SearchInput from '../../../browser/ui/SearchInput.svelte'

  let asked = $state('')
</script>

<div class="ui-stack">
  <SearchInput label="Search books" onsearch={(text) => { asked = text }} />
  <p>Asked for: <code>{asked || 'nothing'}</code></p>
</div>
