<script lang="ts">
  import Button from '../../../browser/ui/Button.svelte'
  import FolderPicker from '../../../browser/ui/FolderPicker.svelte'

  let open = $state(false)
  let chosen = $state('')
  const names = ['Archive', 'Books', 'Comics', 'Films', 'Series']
  // A service asks its server.
  const folders = async (path: string) => (path.split('/').length > 4 ? [] : path.endsWith('Archive') ? Array.from({ length: 60 }, (_, i) => `${path}/${1966 + i}`) : names.map((name) => `${path}/${name}`))
</script>

<div class="ui-row">
  <Button onclick={() => { open = true }}>Choose a folder</Button>
  <span class="ui-muted">{chosen}</span>
</div>
<FolderPicker bind:open title="Choose a folder" root="/media" start={chosen} {folders} onpick={(path) => { chosen = path }} />
