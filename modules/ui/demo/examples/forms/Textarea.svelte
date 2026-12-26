<script lang="ts">
  import Field from '../../../browser/ui/Field.svelte'
  import Textarea from '../../../browser/ui/Textarea.svelte'

  let text = $state('Press Enter a few times\nat the end of this.')
</script>

<div class="ui-stack">
  <Field label="Notes"><Textarea placeholder="Anything" /></Field>
  <Field label="Grows with its text"><Textarea grow rows={2} bind:value={text} /></Field>
</div>
