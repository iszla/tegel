<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:bab92a1e1c941f1e8ca776437dfa16bf09ce3c9a430e69ead876582580121516 -->
<!-- @component A day, "2026-12-26", or with `type` a time or both, in the browser's own picker. -->
<script lang="ts">
  import type { HTMLInputAttributes } from 'svelte/elements'
  import Input from './Input.svelte'

  let { value = $bindable(''), type = 'date', ...rest }: {
    value?: string
    type?: 'date' | 'time' | 'datetime-local'
  } & Omit<HTMLInputAttributes, 'value' | 'type'> = $props()
</script>

<Input bind:value {type} {...rest} />
