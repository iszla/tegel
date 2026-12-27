<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:dc17c36a8f2b8b9ae85681356f8eea3120015535e867d45e7e3bc53462d3868d -->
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
