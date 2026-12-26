<script lang="ts">
  import Icon from '../../../browser/ui/Icon.svelte'

  const names = ['x', 'check', 'plus', 'down', 'up', 'left', 'right', 'arrow-up', 'arrow-down', 'search', 'copy', 'menu', 'more', 'sort', 'columns', 'grip', 'info', 'ok', 'warn', 'bad', 'upload', 'sun', 'moon', 'system', 'sign-out', 'empty', 'spinner'] as const
</script>

<div class="ui-row" style:gap="1rem">
  {#each names as name (name)}<Icon {name} label={name} style="width: 1.5rem; height: 1.5rem" />{/each}
</div>
