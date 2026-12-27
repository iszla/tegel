<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:06181a79c5ca73b1d33730fbf94c1993f2705a32d3a90c2fa53b98c51900eb77 -->
<!-- @component Any number of a few options, all in view. `value` keeps what it has no option for. -->
<script lang="ts" generics="T extends string | number">
  import Checkbox from './Checkbox.svelte'

  let { label, value = $bindable([]), options, row = false, disabled = false, onchange }: {
    label: string
    value?: T[]
    options: { value: T; label: string; help?: string; disabled?: boolean }[]
    /** Beside each other. */
    row?: boolean
    disabled?: boolean
    onchange?: (value: T[]) => void
  } = $props()

  // Not bind:group, which would drop a value that isn't among the options.
  function change(one: T, on: boolean) {
    value = on ? [...value, one] : value.filter((v) => v !== one)
    onchange?.(value)
  }
</script>

<fieldset class="ui-field" {disabled}>
  <legend class="ui-field-label" style:margin-bottom="0.5em">{label}</legend>
  <div class={row ? 'ui-options-row' : 'ui-options'}>
    {#each options as option (option.value)}
      <Checkbox bind:checked={() => value.includes(option.value), (on) => change(option.value, on)} help={option.help} disabled={option.disabled}>{option.label}</Checkbox>
    {/each}
  </div>
</fieldset>
