<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:4253885ce1fd001aba79dbca630afadd5e05efc693f81ab5fbdaf481c1d7a9ca -->
<!-- @component What a page is about, with something of less weight beside it: facts, or what happened. On a narrow screen that comes after. `line` puts a line between them. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { side, line = false, children }: { side: Snippet; line?: boolean; children: Snippet } = $props()
</script>

<div class={['ui-aside', line && 'ui-aside-line']}>
  <div class="ui-stack">{@render children()}</div>
  <div class="ui-stack">{@render side()}</div>
</div>
