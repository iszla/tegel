<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:043254804bdabdc0ebdb83d9d7d1335df7a43afeb08de7b390a07fca87cd2235 -->
<!-- @component A dialog with a form. `onsave` saves; when it throws, the dialog stays open and says why. -->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from './Button.svelte'
  import Dialog from './Dialog.svelte'
  import Failure from './Failure.svelte'
  import { Action } from './load.svelte'
  import { language } from './words.svelte'

  let { open = $bindable(false), title, size, action, danger = false, mayclose, onsave, onclose, extra, children }: {
    open?: boolean
    title: string
    size?: 'sm' | 'md' | 'lg' | 'xl'
    /** What the button does; "Save" by default. */
    action?: string
    danger?: boolean
    mayclose?: () => boolean | Promise<boolean>
    onsave: (form: FormData) => unknown
    onclose?: () => void
    /** More buttons, on the other side: Delete, Test. */
    extra?: Snippet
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
    {#if extra}<div class="ui-row ui-dialog-extra">{@render extra()}</div>{/if}
    <Button onclick={async () => { if (!saving.busy && (!mayclose || await mayclose())) close() }}>{language.t.cancel}</Button>
    <Button type="submit" variant={danger ? 'danger' : 'primary'} busy={saving.busy}>{action ?? language.t.save}</Button>
  {/snippet}
</Dialog>
