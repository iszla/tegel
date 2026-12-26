<script lang="ts">
  import Button from '../../../browser/Button.svelte'
  import Icon from '../../../browser/Icon.svelte'
  import Tooltip from '../../../browser/Tooltip.svelte'
</script>

<div class="ui-row">
  <Tooltip text="Download"><Button square aria-label="Download"><Icon name="arrow-down" /></Button></Tooltip>
  <Tooltip text="Reads every file again, which takes a few minutes"><Button>Scan</Button></Tooltip>
</div>
