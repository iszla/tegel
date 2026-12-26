<script lang="ts">
  import Checkbox from '../../../browser/ui/Checkbox.svelte'

  let mail = $state(true)
  let push = $state(false)
</script>

<div class="ui-options">
  <Checkbox bind:checked={() => mail && push, (all) => { mail = push = all }} indeterminate={mail !== push}>Everything</Checkbox>
  <Checkbox bind:checked={mail} help="At most once a day.">Send me mail</Checkbox>
  <Checkbox bind:checked={push}>Send me notifications</Checkbox>
  <Checkbox disabled>Disabled</Checkbox>
  <Checkbox checked disabled>Disabled and on</Checkbox>
</div>
