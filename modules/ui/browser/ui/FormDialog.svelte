<!-- @component A dialog with a form. `onsave` saves; when it throws, the dialog stays open and says why. -->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from './Button.svelte'
  import Dialog from './Dialog.svelte'
  import Failure from './Failure.svelte'
  import { Action } from './load.svelte'
  import { language } from './words.svelte'

  let { open = $bindable(false), title, size, action, danger = false, mayclose, onsave, onclose, children }: {
    open?: boolean
    title: string
    size?: 'sm' | 'md' | 'lg'
    /** What the button does; "Save" by default. */
    action?: string
    danger?: boolean
    mayclose?: () => boolean | Promise<boolean>
    onsave: (form: FormData) => unknown
    onclose?: () => void
    children: Snippet
  } = $props()

  const saving = new Action()

  async function form(event: SubmitEvent & { currentTarget: HTMLFormElement }) {
    const data = new FormData(event.currentTarget)
    if (await saving.run(() => onsave(data))) closed()
  }
  function closed() {
    open = false
    saving.error = undefined
    onclose?.()
  }
</script>

<Dialog bind:open {title} {size} mayclose={async () => !saving.busy && (!mayclose || await mayclose())} onclose={() => { saving.error = undefined; onclose?.() }} {form}>
  {@render children()}
  <Failure text={saving.error} />
  {#snippet foot(close)}
    <Button onclick={async () => { if (!saving.busy && (!mayclose || await mayclose())) close() }}>{language.t.cancel}</Button>
    <Button type="submit" variant={danger ? 'danger' : 'primary'} busy={saving.busy}>{action ?? language.t.save}</Button>
  {/snippet}
</Dialog>
