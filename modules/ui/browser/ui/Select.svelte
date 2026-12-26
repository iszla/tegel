<!-- @component The browser's own list of choices. Give `options`, or <option>s as its content. -->
<script lang="ts" generics="T extends string | number">
  import type { Snippet } from 'svelte'
  import type { HTMLSelectAttributes } from 'svelte/elements'
  import { useField } from './field'
  import Icon from './Icon.svelte'

  let { value = $bindable(), options, class: extra, children, ...rest }: {
    value?: T
    options?: { value: T; label: string; disabled?: boolean }[]
    children?: Snippet
  } & Omit<HTMLSelectAttributes, 'value' | 'children' | 'multiple'> = $props()

  const field = useField()
</script>

<div class="ui-control">
  <select bind:value class={['ui-input ui-select', extra]} {...field()} {...rest}>
    {#each options ?? [] as option (option.value)}<option value={option.value} disabled={option.disabled}>{option.label}</option>{/each}
    {@render children?.()}
  </select>
  <span class="ui-control-end"><Icon name="down" /></span>
</div>
