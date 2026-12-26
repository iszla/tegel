<script lang="ts">
  import Button from '../../../browser/ui/Button.svelte'
  import Icon from '../../../browser/ui/Icon.svelte'

  let busy = $state(false)
  let bold = $state(true)
  function work() {
    busy = true
    setTimeout(() => { busy = false }, 2000)
  }
</script>

<div class="ui-stack">
  <div class="ui-row">
    <Button variant="primary">Save</Button>
    <Button>Preview</Button>
    <Button variant="ghost">Skip</Button>
    <Button variant="danger">Delete</Button>
    <Button href="/forms">A link</Button>
    <Button disabled>Disabled</Button>
  </div>
  <div class="ui-row">
    <Button small variant="primary">Small</Button>
    <Button small>Small</Button>
    <Button><Icon name="plus" />With an icon</Button>
    <Button square aria-label="Add"><Icon name="plus" /></Button>
    <Button small square variant="ghost" aria-label="Close"><Icon name="x" /></Button>
    <Button aria-pressed={bold} onclick={() => { bold = !bold }}>Bold</Button>
    <Button variant="primary" {busy} onclick={work}>Press me</Button>
  </div>
</div>
