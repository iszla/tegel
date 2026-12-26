<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:ef565bb5adf67c33195a9a8023fec564a73957aa8de6bfef45de96f79c829c18 -->
<!-- @component One of a few short options, side by side. -->
<script lang="ts" generics="T extends string | number">
  import Icon, { type IconName } from './Icon.svelte'

  let { label, caption = false, help, value = $bindable(), options, disabled = false, onchange }: {
    /** What is chosen. */
    label: string
    /** Shows the label above it, as a `Field` does. */
    caption?: boolean
    /** Under it, with a caption. */
    help?: string
    value?: T
    options: { value: T; label: string; icon?: IconName; disabled?: boolean }[]
    disabled?: boolean
    onchange?: (value: T) => void
  } = $props()

  const id = $props.id()
</script>

{#snippet choice()}
<div class="ui-choice" role="radiogroup" aria-label={label} aria-describedby={caption && help ? `${id}-help` : undefined}>
  {#each options as option (option.value)}
    <label>
      <input type="radio" name={id} value={option.value} bind:group={value} disabled={disabled || option.disabled} onchange={() => onchange?.(option.value)} />
      {#if option.icon}<Icon name={option.icon} />{/if}{option.label}
    </label>
  {/each}
</div>
{/snippet}

{#if caption}
  <div class="ui-field">
    <span class="ui-field-label" aria-hidden="true">{label}</span>
    <div>{@render choice()}</div>
    {#if help}<p class="ui-field-help" id="{id}-help">{help}</p>{/if}
  </div>
{:else}{@render choice()}{/if}
