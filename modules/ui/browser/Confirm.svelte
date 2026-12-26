<!-- @component Shows the questions of `confirm()`. Once, beside the pages. -->
<script lang="ts">
  import Button from './Button.svelte'
  import { questions } from './confirm.svelte'
  import Dialog from './Dialog.svelte'
  import { language } from './words.svelte'

  const asked = $derived(questions.asked)
</script>

{#if asked}
  <Dialog open title={asked.title} size="sm" onclose={() => questions.answer(false)}>
    {#if asked.text}<p>{asked.text}</p>{/if}
    {#snippet foot()}
      <!-- Enter does nothing that can't be undone. -->
      <Button autofocus={asked.danger} onclick={() => questions.answer(false)}>{language.t.cancel}</Button>
      <Button autofocus={!asked.danger} variant={asked.danger ? 'danger' : 'primary'} onclick={() => questions.answer(true)}>{asked.action ?? language.t.ok}</Button>
    {/snippet}
  </Dialog>
{/if}
