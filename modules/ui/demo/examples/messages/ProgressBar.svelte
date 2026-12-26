<script lang="ts">
  import Button from '../../../browser/ui/Button.svelte'
  import ProgressBar from '../../../browser/ui/ProgressBar.svelte'

  let at = $state(0.4)
</script>

<div class="ui-stack">
  <ProgressBar label="Reading" value={at} />
  <ProgressBar label="Files" value={12 / 30} text="12 of 30" tone="ok" />
  <ProgressBar label="Disk" value={0.93} tone="bad" />
  <ProgressBar label="Looking for changes" />
  <Button small onclick={() => { at = at >= 1 ? 0 : at + 0.199 }}>Go on</Button>
</div>
