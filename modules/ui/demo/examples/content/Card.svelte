<script lang="ts">
  import Card from '../../../browser/ui/Card.svelte'
</script>

<div class="ui-stats">
  <Card><b>A card</b><p class="ui-muted">For one thing.</p></Card>
  <Card href="/tables"><b>A link</b><p class="ui-muted">All of it.</p></Card>
  <Card flush><div style:height="4rem" style:background="var(--accent-soft)"></div><p style:padding="0.6rem 1rem">To the edges</p></Card>
</div>
