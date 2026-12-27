<script lang="ts">
  import Details from '../../../browser/ui/Details.svelte'
  import Field from '../../../browser/ui/Field.svelte'
  import Input from '../../../browser/ui/Input.svelte'
</script>

<Details label="More about the book">
  <div class="ui-fields">
    <Field label="Publisher"><Input /></Field>
    <Field label="Edition"><Input /></Field>
  </div>
</Details>
