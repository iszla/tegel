<!-- @component Something to copy, such as a key or an address, with a button that does it. -->
<script lang="ts">
  import Button from './Button.svelte'
  import Field from './Field.svelte'
  import Icon from './Icon.svelte'
  import Input from './Input.svelte'
  import { language } from './words.svelte'

  let { label, value, help }: { label: string; value: string; help?: string } = $props()

  let element = $state<HTMLInputElement>()
  let result = $state<'copied' | 'failed'>()
  let timer: ReturnType<typeof setTimeout> | undefined

  async function copy() {
    clearTimeout(timer)
    try {
      await navigator.clipboard.writeText(value)
      result = 'copied'
      timer = setTimeout(() => { result = undefined }, 2500)
    } catch {
      // Without https the browser has no clipboard.
      result = 'failed'
      element?.select()
    }
  }
</script>

<Field {label} {help} error={result === 'failed' ? language.t.copyFailed : undefined}>
  <div class="ui-row" style:flex-wrap="nowrap">
    <Input bind:element {value} readonly onfocus={() => element?.select()} />
    <Button onclick={copy}><Icon name={result === 'copied' ? 'check' : 'copy'} />{result === 'copied' ? language.t.copied : language.t.copy}</Button>
  </div>
</Field>
<span class="ui-hidden" role="status">{result === 'copied' ? language.t.copied : ''}</span>
