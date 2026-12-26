<!-- @component Text of several lines. With `grow` it gets as high as its text, where the browser can. -->
<script lang="ts">
  import type { HTMLTextareaAttributes } from 'svelte/elements'
  import { useField } from './field'

  let { value = $bindable(''), rows = 3, grow = false, class: extra, ...rest }: {
    value?: string
    grow?: boolean
  } & Omit<HTMLTextareaAttributes, 'value'> = $props()

  const field = useField()
</script>

<textarea bind:value {rows} class={['ui-input', grow && 'ui-input-grow', extra]} {...field()} {...rest}></textarea>
