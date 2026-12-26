<script lang="ts">
  import Icon from '../../../browser/ui/Icon.svelte'
  import Menu from '../../../browser/ui/Menu.svelte'
  import MenuItem from '../../../browser/ui/MenuItem.svelte'
  import { toast } from '../../../browser/ui/toast.svelte'

  let covers = $state(true)
  let series = $state(false)
</script>

<div class="ui-row">
  <Menu button="New">
    <MenuItem icon="plus" onclick={() => toast.ok('A list was made')}>List</MenuItem>
    <MenuItem href="/forms" hint="Forms">A link</MenuItem>
    <MenuItem disabled>Not allowed</MenuItem>
    <hr />
    <MenuItem danger icon="x" onclick={() => toast.bad('Not really')}>Delete everything</MenuItem>
  </Menu>
  <Menu button="Show">
    <MenuItem checked={covers} onclick={() => { covers = !covers }}>Covers</MenuItem>
    <MenuItem checked={series} onclick={() => { series = !series }}>Series</MenuItem>
  </Menu>
  <Menu {button} label="More" square variant="ghost">
    <MenuItem>Rename</MenuItem>
    <MenuItem>Move</MenuItem>
  </Menu>
</div>

{#snippet button()}<Icon name="more" />{/snippet}
