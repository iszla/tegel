<script lang="ts">
  import MenuItem from '../../../browser/MenuItem.svelte'
  import UserMenu from '../../../browser/UserMenu.svelte'
  import { toast } from '../../../browser/toast.svelte'
</script>

<UserMenu name="Tove Jansson" sub="tove@example.org" onsignout={() => toast.info('Signed out')}>
  <MenuItem href="/forms">Settings</MenuItem>
</UserMenu>
