<script lang="ts">
  import Checkbox from '../../../browser/Checkbox.svelte'
  import Field from '../../../browser/Field.svelte'
  import Input from '../../../browser/Input.svelte'
  import SaveBar from '../../../browser/SaveBar.svelte'
  import { Action } from '../../../browser/load.svelte'

  let saved = $state('Books')
  let name = $state('Books')
  let fail = $state(false)
  const saving = new Action()

  async function save() {
    await new Promise((done) => setTimeout(done, 800))
    if (fail) throw new Error('The server didn’t answer.')
    saved = name
  }
</script>

<form class="ui-stack" onsubmit={(event) => { event.preventDefault(); void saving.run(save) }}>
  <Field label="Name of the library"><Input bind:value={name} /></Field>
  <Checkbox bind:checked={fail}>Fail when I save</Checkbox>
  <SaveBar dirty={name !== saved} busy={saving.busy} error={saving.error} onreset={() => { name = saved; saving.error = undefined }} />
</form>
