<script lang="ts">
  import Field from '../../../browser/ui/Field.svelte'
  import Input from '../../../browser/ui/Input.svelte'

  let name = $state('Ada')
  let email = $state('ada.example.org')
</script>

<div class="ui-stack">
  <Field label="Name" help="Shown to everybody.">
    <Input bind:value={name} />
  </Field>
  <Field label="E-mail" error={email.includes('@') ? undefined : 'An address has an @ in it.'}>
    <Input type="email" bind:value={email} />
  </Field>
  <Field label="Telephone" optional>
    <Input type="tel" />
  </Field>
</div>
