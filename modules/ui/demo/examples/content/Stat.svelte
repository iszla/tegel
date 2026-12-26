<script lang="ts">
  import Icon from '../../../browser/Icon.svelte'
  import Stat from '../../../browser/Stat.svelte'
  import { language } from '../../../browser/words.svelte'
</script>

<div class="ui-stats">
  <Stat label="Books" value={language.number(1284)} sub="41 since last month" />
  <Stat label="Read" value={language.number(0.37, { style: 'percent' })} />
  <Stat label="This week" value="6 h 20 min">
    {#snippet sub()}<Icon name="arrow-up" />40 min more than last week{/snippet}
  </Stat>
</div>
