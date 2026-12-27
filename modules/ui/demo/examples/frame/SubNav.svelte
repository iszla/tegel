<script lang="ts">
  import SubNav from '../../../browser/ui/SubNav.svelte'

  const groups = [
    { items: [{ href: '/frame', label: 'General' }, { href: '/frame/members', label: 'Members' }] },
    { label: 'Tasks', items: [{ href: '/frame/statuses', label: 'Statuses' }, { href: '/frame/sizes', label: 'Sizes' }] },
  ]
</script>

<SubNav label="Settings" {groups} path="/frame"><p>What the chosen one leads to.</p></SubNav>
