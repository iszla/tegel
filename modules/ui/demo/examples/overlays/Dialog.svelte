<script lang="ts">
  import Button from '../../../browser/ui/Button.svelte'
  import Combobox from '../../../browser/ui/Combobox.svelte'
  import Dialog from '../../../browser/ui/Dialog.svelte'
  import Field from '../../../browser/ui/Field.svelte'
  import Input from '../../../browser/ui/Input.svelte'
  import Menu from '../../../browser/ui/Menu.svelte'
  import MenuItem from '../../../browser/ui/MenuItem.svelte'
  import { confirm } from '../../../browser/ui/confirm.svelte'

  let open = $state(false)
  let inner = $state(false)
  let large = $state(false)
  let widest = $state(false)
  let guarded = $state(false)
  let text = $state('')
</script>

<div class="ui-row">
  <Button onclick={() => { open = true }}>Open</Button>
  <Button onclick={() => { large = true }}>Large, with long content</Button>
  <Button onclick={() => { widest = true }}>As wide as a table needs</Button>
  <Button onclick={() => { text = ''; guarded = true }}>Asks before it closes</Button>
</div>

<Dialog bind:open title="About this book">
  <p>Escape, the cross and a press outside close it.</p>
  <div class="ui-row">
    <Menu button="A menu inside"><MenuItem>One</MenuItem><MenuItem>Two</MenuItem></Menu>
    <Button onclick={() => { inner = true }}>Another dialog</Button>
  </div>
  <Field label="Author"><Combobox options={['Tove Jansson', 'Terry Pratchett']} /></Field>
  <Dialog bind:open={inner} title="On top" size="sm"><p>Only this one closes.</p></Dialog>
  {#snippet foot(close)}<Button variant="primary" onclick={close}>Done</Button>{/snippet}
</Dialog>

<Dialog bind:open={large} title="Terms" size="lg">
  {#each { length: 25 }, i}<p>{i + 1}. The heading and the buttons stay in view while this scrolls.</p>{/each}
  {#snippet foot(close)}<Button onclick={close}>Close</Button>{/snippet}
</Dialog>

<Dialog bind:open={widest} title="Every column" size="xl"><p>Up to 80rem, and never wider than the window.</p></Dialog>

<Dialog bind:open={guarded} title="A note" mayclose={() => !text || confirm({ title: 'Drop the note?', action: 'Drop', danger: true })}>
  <Field label="Write something, and press Escape"><Input bind:value={text} /></Field>
</Dialog>
