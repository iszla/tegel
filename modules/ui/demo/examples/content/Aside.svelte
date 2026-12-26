<script lang="ts">
  import Aside from '../../../browser/ui/Aside.svelte'
  import Card from '../../../browser/ui/Card.svelte'
</script>

<Aside line>
  <Card>What the page is about.</Card>
  {#snippet side()}<p class="ui-muted">Beside it on a wide screen, and after it on a phone.</p>{/snippet}
</Aside>
