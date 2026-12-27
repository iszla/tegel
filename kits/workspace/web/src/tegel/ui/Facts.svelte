<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:be6ea20f8cf311c48b9ad5fe1690578436be9486dc7e2b8ea69b55ea2d051c67 -->
<!-- @component What there is to know about one thing: a `Fact` for each. The names are above their values when it is narrow. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { children }: { children: Snippet } = $props()
</script>

<div class="ui-facts"><dl>{@render children()}</dl></div>
