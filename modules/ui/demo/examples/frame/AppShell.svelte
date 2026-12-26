<script lang="ts">
  import Choice from '../../../browser/ui/Choice.svelte'

  let nav = $state<'side' | 'top'>('top')
  let width = $state('100%')
</script>

<div class="ui-stack">
  <Choice label="Pages" bind:value={nav} options={[{ value: 'side', label: 'At the side' }, { value: 'top', label: 'Across the top' }]} />
  <p>These pages are in one already. A window of its own shows both, also as on a phone:</p>
  <iframe title="A service" src="/shell.html?nav={nav}" style:width={width} style:height="24rem" style:border="1px solid var(--line-strong)"></iframe>
  <Choice label="Width" bind:value={width} options={[{ value: '100%', label: 'Wide' }, { value: '375px', label: 'Phone' }]} />
</div>
