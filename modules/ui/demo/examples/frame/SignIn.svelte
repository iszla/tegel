<script lang="ts">
  import Choice from '../../../browser/ui/Choice.svelte'

  let show = $state<'both' | 'first' | 'provider'>('provider') // the others take the focus
</script>

<div class="ui-stack">
  <Choice label="Show" bind:value={show} options={[{ value: 'provider', label: 'Provider only' }, { value: 'both', label: 'Password and provider' }, { value: 'first', label: 'First account' }]} />
  <iframe title="Signing in" src="/shell.html?signin={show}" style:width="100%" style:height="34rem" style:border="1px solid var(--line-strong)"></iframe>
</div>
