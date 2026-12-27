<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:d54733687721a0499df7d60d76c78410a224c5e7f09735fbbf25e546d182c417 -->
<!-- @component One of the `Facts`: a `value`, which can be a link, or more as content. Nothing while it has neither. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { label, value, href, children }: { label: string; value?: string; href?: string; children?: Snippet } = $props()
</script>

{#if value || children}
  <div class="ui-fact">
    <dt>{label}</dt>
    <dd>{#if children}{@render children()}{:else if href}<a class="ui-link" {href}>{value}</a>{:else}{value}{/if}</dd>
  </div>
{/if}
