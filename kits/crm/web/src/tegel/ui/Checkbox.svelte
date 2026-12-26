<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:ac2ddb5e5b6ea23bf95a082ce468f6bcdfa81ac76a7ff97b7929cac53ed9ed10 -->
<!-- @component A yes or no, with its text. One without text beside it needs an `aria-label`. -->
<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { HTMLInputAttributes } from 'svelte/elements'

  let { checked = $bindable(false), indeterminate = false, help, children, class: extra, ...rest }: {
    checked?: boolean
    /** Neither: some of what it stands for. */
    indeterminate?: boolean
    help?: string
    children?: Snippet
  } & Omit<HTMLInputAttributes, 'checked' | 'type' | 'children'> = $props()

  const id = $props.id()
</script>

<label class={['ui-check', extra]}>
  <input type="checkbox" bind:checked {indeterminate} aria-describedby={help ? id : undefined} {...rest} />
  {#if children}<span class="ui-check-text"><span>{@render children()}</span>{#if help}<span {id} class="ui-field-help">{help}</span>{/if}</span>{/if}
</label>
