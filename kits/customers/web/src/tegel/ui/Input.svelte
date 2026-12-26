<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:aedc7c8ef1348e301b1a655a5cb8bed0a06edbacd01786a31ebb80eb9da23874 -->
<!-- @component A line of text. `before` and `after` are short texts inside it, such as "https://" or "kr". -->
<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'
  import { useField } from './field'

  let { value = $bindable(''), element = $bindable(), before, after, class: extra, ...rest }: {
    value?: string
    element?: HTMLInputElement
    before?: string
    after?: string
  } & Omit<HTMLInputAttributes, 'value'> = $props()

  const field = useField()
  let start = $state(0)
  let end = $state(0)
</script>

{#snippet input()}
  <input bind:this={element} bind:value class={['ui-input', extra]} style:padding-inline-start={start ? `calc(${start}px + 1.1em)` : undefined} style:padding-inline-end={end ? `calc(${end}px + 1.1em)` : undefined} {...field()} {...rest} />
{/snippet}

{#if before || after}
  <div class="ui-control">
    {#if before}<span class="ui-control-start" bind:offsetWidth={start}>{before}</span>{/if}
    {@render input()}
    {#if after}<span class="ui-control-end" bind:offsetWidth={end}>{after}</span>{/if}
  </div>
{:else}
  {@render input()}
{/if}
