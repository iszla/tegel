<script lang="ts">
  import MenuItem from '../../../browser/ui/MenuItem.svelte'
  import UserMenu from '../../../browser/ui/UserMenu.svelte'
  import { toast } from '../../../browser/ui/toast.svelte'
</script>

<UserMenu name="Tove Jansson" sub="tove@example.org" onsignout={() => toast.info('Signed out')}>
  <MenuItem href="/forms">Settings</MenuItem>
</UserMenu>
