<script lang="ts">
  import Avatar from '../../../browser/ui/Avatar.svelte'
  import Button from '../../../browser/ui/Button.svelte'
  import Icon from '../../../browser/ui/Icon.svelte'
  import List from '../../../browser/ui/List.svelte'
  import ListItem from '../../../browser/ui/ListItem.svelte'
  import Tag from '../../../browser/ui/Tag.svelte'
</script>

<List label="People">
  <ListItem title="Tove Jansson" href="/content" sub={['Author', 'Helsinki']}>
    {#snippet before()}<Avatar name="Tove Jansson" />{/snippet}
    {#snippet after()}<Tag text="Member" /><Button variant="ghost" square aria-label="Remove Tove Jansson"><Icon name="x" /></Button>{/snippet}
  </ListItem>
  <ListItem icon="info" title="With an icon" sub="And a line under it" />
  <ListItem icon="check" title="Already done" dim />
</List>
