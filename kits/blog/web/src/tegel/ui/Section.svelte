<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:2626060f2914f89133cbcb790a62fa8acf662df217bb6d9f63d2072a04fec652 -->
<!-- @component A part of a page, under its own heading. -->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { title, sub, level = 2, id, actions, children }: {
    title: string
    sub?: string
    level?: 2 | 3 | 4
    id?: string
    actions?: Snippet
    children: Snippet
  } = $props()

  const own = $props.id()
</script>

<section class="ui-section" {id} aria-labelledby={own}>
  <div class="ui-section-head">
    <div>
      <svelte:element this={`h${level}`} id={own}>{title}</svelte:element>
      {#if sub}<p>{sub}</p>{/if}
    </div>
    {#if actions}<div class="ui-row">{@render actions()}</div>{/if}
  </div>
  {@render children()}
</section>
