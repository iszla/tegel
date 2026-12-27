<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:1b0046208e981aaa5aea4429c83e0202e7d50a51e8e8495fba55357189912fae -->
<!-- @component Saves or undoes the changes to a page of settings, at the bottom of the window while there are any. Inside a <form> it sends the form when there is no `onsave`. -->
<script lang="ts">
  import { bar } from './bar'
  import Button from './Button.svelte'
  import Failure from './Failure.svelte'
  import { language } from './words.svelte'

  let { dirty, busy = false, error, text, onsave, onreset }: {
    dirty: boolean
    busy?: boolean
    error?: string
    text?: string
    onsave?: () => void
    onreset?: () => void
  } = $props()
</script>

{#if dirty || busy}
  <div {@attach bar} class="ui-bulk">
    {#if error}<div style:flex-basis="100%"><Failure text={error} /></div>{/if}
    <span class="ui-bulk-text" role="status">{busy ? language.t.saving : text ?? language.t.unsaved}</span>
    {#if onreset}<Button variant="ghost" disabled={busy} onclick={onreset}>{language.t.undo}</Button>{/if}
    <Button variant="primary" type={onsave ? 'button' : 'submit'} {busy} onclick={onsave}>{language.t.save}</Button>
  </div>
{/if}
