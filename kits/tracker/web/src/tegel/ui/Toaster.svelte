<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:b854109c4447f69a4754e8b24908a0be9605ee44b4e89ce4a969245190489308 -->
<!-- @component Shows the messages of `toast`. Once, beside the pages. They stay above `BulkBar` and `SaveBar`; `--ui-below` lifts all of these above something of your own at the bottom. -->
<script lang="ts">
  import Button from './Button.svelte'
  import Icon from './Icon.svelte'
  import { toast } from './toast.svelte'
  import { language } from './words.svelte'

  let list: HTMLElement

  // Shown anew for each message: what opened last is on top, also of a dialog.
  $effect(() => {
    const some = toast.list.length > 0
    list.hidePopover()
    if (some) list.showPopover()
  })
</script>

<div bind:this={list} popover="manual" role="region" aria-label={language.t.notifications} class="ui-toasts">
  {#each toast.list as message (message.id)}
    <div role={message.tone === 'ok' || message.tone === 'info' ? 'status' : 'alert'} class="ui-notice ui-notice-pop ui-tone-{message.tone}"
      onpointerenter={() => toast.pause(message.id)} onpointerleave={() => toast.resume(message)}
      onfocusin={() => toast.pause(message.id)} onfocusout={() => toast.resume(message)}>
      <Icon name={message.tone} />
      <span class="ui-notice-text">{message.text}</span>
      {#if message.action}<Button small variant="ghost" onclick={() => { message.action!.run(); toast.dismiss(message.id) }}>{message.action.label}</Button>{/if}
      <Button small square variant="ghost" aria-label={language.t.dismiss} onclick={() => toast.dismiss(message.id)}><Icon name="x" /></Button>
    </div>
  {/each}
</div>
