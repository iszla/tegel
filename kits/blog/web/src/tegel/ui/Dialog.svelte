<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:4cbfb9ae901882983da5bbc2393bcc04730f922f2d62b8d04bc642922b98f67f -->
<!--
@component
A window over the page. The browser keeps the keyboard inside, and gives the
focus back when it closes. Escape, the cross and a press outside close it,
unless `mayclose` says no. It is as high as it needs, up to the window. With `ui-dialog-list` on a list in
it, only the list scrolls and what is around it stays in view.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import Button from './Button.svelte'
  import Icon from './Icon.svelte'
  import { modal } from './modal'
  import { language } from './words.svelte'

  let { open = $bindable(false), title, size = 'md', mayclose, onclose, foot, form, children }: {
    open?: boolean
    title: string
    /** "xl" is for a table with many columns. */
    size?: 'sm' | 'md' | 'lg' | 'xl'
    /** Asked before it closes, such as about unsaved changes. */
    mayclose?: () => boolean | Promise<boolean>
    onclose?: () => void
    /** The buttons at the bottom. */
    foot?: Snippet<[close: () => void]>
    /** Makes it a form, and gets what was sent. `FormDialog` does more of the work. */
    form?: (event: SubmitEvent & { currentTarget: HTMLFormElement }) => void
    children: Snippet<[close: () => void]>
  } = $props()

  const id = $props.id()

  function close() {
    open = false
    onclose?.()
  }
  async function dismiss() {
    if (!mayclose || await mayclose()) close()
  }
  // Not left to the browser, which closes it whatever we say when asked twice.
  function onkeydown(event: KeyboardEvent & { currentTarget: HTMLElement }) {
    if (event.key !== 'Escape' || event.defaultPrevented) return
    if ((event.target as Element).closest('dialog') !== event.currentTarget) return
    // A menu that is open inside closes first, by itself.
    if (event.currentTarget.querySelector('[popover="auto"]')) return
    event.preventDefault()
    void dismiss()
  }
</script>

{#snippet inside()}
  <div class="ui-dialog-body">{@render children(close)}</div>
  {#if foot}<div class="ui-dialog-foot">{@render foot(close)}</div>{/if}
{/snippet}

{#if open}
  <!-- A press outside closes; Escape is its key. -->
  <dialog {@attach modal} tabindex="-1" aria-labelledby={id} class={['ui-dialog', size !== 'md' && `ui-dialog-${size}`]}
    oncancel={(event) => { if (event.target !== event.currentTarget) return; event.preventDefault(); void dismiss() }}
    onpointerdown={(event) => { if (event.target === event.currentTarget) void dismiss() }}
    {onkeydown}>
    <div class="ui-dialog-in">
      <div class="ui-dialog-head">
        <h2 {id}>{title}</h2>
        <Button variant="ghost" square aria-label={language.t.close} onclick={() => void dismiss()}><Icon name="x" /></Button>
      </div>
      {#if form}<form onsubmit={(event) => { event.preventDefault(); form(event) }}>{@render inside()}</form>{:else}{@render inside()}{/if}
    </div>
  </dialog>
{/if}
