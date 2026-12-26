<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:8ad52b20c95e94d766b378c1468f417aa7c0d9dbbd3e3341d29bd26431e461c4 -->
<!-- @component One of a few options, all in view. For short ones, `Choice` takes less room. -->
<script lang="ts" generics="T extends string | number">
  let { label, value = $bindable(), options, row = false, disabled = false, name, onchange }: {
    label: string
    value?: T
    options: { value: T; label: string; help?: string; disabled?: boolean }[]
    /** Beside each other. */
    row?: boolean
    disabled?: boolean
    name?: string
    onchange?: (value: T) => void
  } = $props()

  const id = $props.id()
</script>

<fieldset class="ui-field" {disabled}>
  <legend class="ui-field-label" style:margin-bottom="0.5em">{label}</legend>
  <div class={row ? 'ui-options-row' : 'ui-options'}>
    {#each options as option, i (option.value)}
      <label class="ui-check">
        <input type="radio" name={name ?? id} value={option.value} bind:group={value} disabled={option.disabled} aria-describedby={option.help ? `${id}-${i}` : undefined} onchange={() => onchange?.(option.value)} />
        <span class="ui-check-text"><span>{option.label}</span>{#if option.help}<span id="{id}-{i}" class="ui-field-help">{option.help}</span>{/if}</span>
      </label>
    {/each}
  </div>
</fieldset>
