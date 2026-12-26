<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:fa8c0211234d34783c877737c24ebe9b53c13951aaf16bbce9aca064de2da8cc -->
<!-- @component Something to copy, such as a key or an address, with a button that does it. -->
<script lang="ts">
  import Button from './Button.svelte'
  import Field from './Field.svelte'
  import Icon from './Icon.svelte'
  import Input from './Input.svelte'
  import Textarea from './Textarea.svelte'
  import { language } from './words.svelte'

  let { label, value, help, rows = 1 }: { label: string; value: string; help?: string; /** For a long one, such as a command. */ rows?: number } = $props()

  let element = $state<HTMLInputElement | HTMLTextAreaElement>()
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
  <div class="ui-row" style:flex-wrap="nowrap" style:align-items={rows > 1 ? 'flex-start' : undefined}>
    {#if rows > 1}<Textarea {rows} {value} readonly class="ui-copy-long" onfocus={(event) => { element = event.currentTarget; element.select() }} />
    {:else}<Input bind:element={() => element as HTMLInputElement, (next) => { element = next }} {value} readonly onfocus={() => element?.select()} />{/if}
    <Button onclick={copy}><Icon name={result === 'copied' ? 'check' : 'copy'} />{result === 'copied' ? language.t.copied : language.t.copy}</Button>
  </div>
</Field>
<span class="ui-hidden" role="status">{result === 'copied' ? language.t.copied : ''}</span>
