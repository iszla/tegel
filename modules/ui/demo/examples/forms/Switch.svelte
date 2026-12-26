<script lang="ts">
  import Switch from '../../../browser/Switch.svelte'
  import { toast } from '../../../browser/toast.svelte'

  let on = $state(true)
  let allowed = $state(false)
</script>

<div class="ui-options">
  <Switch bind:checked={on} help="Changes at once.">Watch the folder</Switch>
  <Switch checked={allowed} onchange={() => toast.warn('The server said no')}>Is refused, and never shows as on</Switch>
  <Switch checked disabled>Disabled</Switch>
</div>
