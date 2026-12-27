<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:0574ab1956c9fbdbeda8c1def504097988da41cab0da7b99be053dc0627b291a -->
<!-- @component Shows the questions of `confirm()` and `choose()`. Once, beside the pages. -->
<script lang="ts">
  import Button from './Button.svelte'
  import { questions } from './confirm.svelte'
  import Dialog from './Dialog.svelte'
  import { language } from './words.svelte'

  const asked = $derived(questions.asked)
  // Enter does nothing that can't be undone.
  const careful = $derived(asked?.answers.some((answer) => answer.variant === 'danger'))
</script>

{#if asked}
  <Dialog open title={asked.title} size="sm" onclose={() => questions.answer(undefined)}>
    {#if asked.text}<p>{asked.text}</p>{/if}
    {#snippet foot()}
      <Button autofocus={careful} onclick={() => questions.answer(undefined)}>{language.t.cancel}</Button>
      {#each asked.answers as { value, label, variant }, i (i)}<Button autofocus={!careful && i === 0} {variant} onclick={() => questions.answer(value)}>{label}</Button>{/each}
    {/snippet}
  </Dialog>
{/if}
