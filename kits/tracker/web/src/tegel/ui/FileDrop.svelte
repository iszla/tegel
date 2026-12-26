<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:7ec492a910c2fd3dc633f08bafc2e77e0406776db13159447f97d8f12864dd0e -->
<!-- @component Takes files that are dropped on it or chosen. Those of another type than `accept`, or larger than `max` bytes, are refused with the reason. -->
<script lang="ts">
  import Button from './Button.svelte'
  import Failure from './Failure.svelte'
  import Icon from './Icon.svelte'
  import { language } from './words.svelte'

  let { onfiles, accept = '', max = Infinity, multiple = false, busy = false, label, help }: {
    onfiles: (files: File[]) => void
    /** As for <input type="file">: ".epub,image/*". */
    accept?: string
    max?: number
    multiple?: boolean
    busy?: boolean
    label?: string
    help?: string
  } = $props()

  let input: HTMLInputElement
  let over = $state(false)
  let problems = $state<string[]>([])

  const allowed = (file: File) => {
    const kinds = accept.split(',').map((kind) => kind.trim().toLowerCase()).filter(Boolean)
    return !kinds.length || kinds.some((kind) => (kind.startsWith('.') ? file.name.toLowerCase().endsWith(kind) : kind.endsWith('/*') ? file.type.startsWith(kind.slice(0, -1)) : file.type === kind))
  }
  const size = (bytes: number) => (bytes >= 1e6 ? language.number(bytes / 1e6, { style: 'unit', unit: 'megabyte', maximumFractionDigits: 1 }) : language.number(Math.ceil(bytes / 1e3), { style: 'unit', unit: 'kilobyte' }))

  function take(list: FileList | null | undefined) {
    const files = [...(list ?? [])]
    problems = []
    if (busy || !files.length) return
    if (files.length > 1 && !multiple) { problems = [language.t.oneFile]; return }
    const good = files.filter((file) => {
      const problem = !allowed(file) ? language.t.wrongType(file.name) : file.size > max ? language.t.tooLarge(file.name, size(max)) : undefined
      if (problem) problems.push(problem)
      return !problem
    })
    if (good.length) onfiles(good)
  }
  const files = (event: DragEvent) => event.dataTransfer?.types.includes('Files')
</script>

<div role="group" aria-label={label ?? (multiple ? language.t.dropFiles : language.t.dropFile)} class={['ui-drop', over && 'ui-drop-over']}
  ondragover={(event) => { if (!files(event)) return; event.preventDefault(); over = !busy }}
  ondragleave={(event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) over = false }}
  ondrop={(event) => { if (!files(event)) return; event.preventDefault(); over = false; take(event.dataTransfer?.files) }}>
  <Icon name="upload" />
  <span class="ui-drop-label">{label ?? (multiple ? language.t.dropFiles : language.t.dropFile)}</span>
  {#if help}<span class="ui-drop-help">{help}</span>{/if}
  <Button {busy} onclick={() => input.click()}>{multiple ? language.t.chooseFiles : language.t.chooseFile}</Button>
  <input bind:this={input} type="file" hidden {accept} {multiple} onchange={(event) => { take(event.currentTarget.files); event.currentTarget.value = '' }} />
</div>
<Failure text={problems.join(' ') || undefined} />
