<!-- @component A yes or no, with its text. `label` names one that has no text beside it. -->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { HTMLInputAttributes } from 'svelte/elements'

  let { checked = $bindable(false), indeterminate = false, label, help, children, class: extra, ...rest }: {
    checked?: boolean
    /** Neither: some of what it stands for. */
    indeterminate?: boolean
    label?: string
    help?: string
    children?: Snippet
  } & Omit<HTMLInputAttributes, 'checked' | 'type' | 'children'> = $props()

  const id = $props.id()
</script>

<label class={['ui-check', extra]}>
  <input type="checkbox" bind:checked {indeterminate} aria-label={children ? undefined : label} aria-describedby={help ? id : undefined} {...rest} />
  {#if children}<span class="ui-check-text"><span>{@render children()}</span>{#if help}<span {id} class="ui-field-help">{help}</span>{/if}</span>{/if}
</label>
