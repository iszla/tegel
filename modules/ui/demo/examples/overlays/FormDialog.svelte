<script lang="ts">
  import Button from '../../../browser/Button.svelte'
  import Field from '../../../browser/Field.svelte'
  import FormDialog from '../../../browser/FormDialog.svelte'
  import Input from '../../../browser/Input.svelte'
  import { toast } from '../../../browser/toast.svelte'

  let open = $state(false)

  async function onsave(form: FormData) {
    await new Promise((done) => setTimeout(done, 700))
    if (form.get('name') === 'Books') throw new Error('There is a list with that name already.')
    toast.ok(`Created ${form.get('name')}`)
  }
</script>

<Button onclick={() => { open = true }}>New list</Button>

<FormDialog bind:open title="New list" action="Create" {onsave}>
  <Field label="Name" help="“Books” is taken, and the server says so.">
    <Input name="name" required autofocus />
  </Field>
</FormDialog>
