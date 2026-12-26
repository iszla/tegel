<!-- @component One of a few short options, side by side. -->
<script lang="ts" generics="T extends string | number">
  import Icon, { type IconName } from './Icon.svelte'

  let { label, value = $bindable(), options, disabled = false, onchange }: {
    /** Not shown: what is chosen. */
    label: string
    value?: T
    options: { value: T; label: string; icon?: IconName; disabled?: boolean }[]
    disabled?: boolean
    onchange?: (value: T) => void
  } = $props()

  const id = $props.id()
</script>

<div class="ui-choice" role="radiogroup" aria-label={label}>
  {#each options as option (option.value)}
    <label>
      <input type="radio" name={id} value={option.value} bind:group={value} disabled={disabled || option.disabled} onchange={() => onchange?.(option.value)} />
      {#if option.icon}<Icon name={option.icon} />{/if}{option.label}
    </label>
  {/each}
</div>
