<script lang="ts">
  import Legend from '../../../browser/ui/Legend.svelte'
  import SplitBar from '../../../browser/ui/SplitBar.svelte'

  const books = [{ name: 'Read', value: 61, color: 'var(--ok)' }, { name: 'Reading', value: 4, color: 'var(--info)' }, { name: 'Unread', value: 38, color: 'var(--line-strong)' }]
</script>

<div class="ui-stack">
  <SplitBar label="Books" parts={books} />
  <Legend names={books} />
  <p>In the theme’s chart colours, with room left up to the total:</p>
  <SplitBar label="Disk, in GB" total={500} parts={[{ name: 'Films', value: 210 }, { name: 'Series', value: 120 }, { name: 'Books', value: 9 }]} />
</div>
