<!-- From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:340c1de7166bb08b4093dff3329365f96de40bffd77122909ff8427fe48a7d52 -->
<!--
@component
The look of a table, whose rows are written by hand: <thead>, <tbody> and so on.
It scrolls sideways when it is too wide. `ui-end` on a cell is for numbers.
With `ui-table-link` on a link or a button in it, all of a row is that link or button.
`DataTable` sorts, chooses columns and more.
-->
<script lang="ts">
  import type { Snippet } from 'svelte'

  let { label, caption, blocks = false, id, width, children }: {
    /** What is in it. */
    label: string
    /** Shows the label above it. */
    caption?: boolean
    /** Rows as blocks on a phone; each <td> needs a `data-label`. */
    blocks?: boolean
    /** Of the part that scrolls. */
    id?: string
    /** The least width of the table, such as `60rem`. Its columns then keep the widths they are given. */
    width?: string
    children: Snippet
  } = $props()

  let wide = $state(0)
  let inner = $state(0)
  // Only one that scrolls is a stop for the keyboard.
  const scrolls = $derived(inner > wide + 1)
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<div {id} bind:clientWidth={wide} class={['ui-table', blocks && 'ui-table-blocks']} role={scrolls ? 'region' : undefined} aria-label={scrolls ? label : undefined} tabindex={scrolls ? 0 : undefined}>
  <table aria-label={caption ? undefined : label} bind:offsetWidth={inner} style:min-width={width} style:table-layout={width && 'fixed'}>
    {#if caption}<caption>{label}</caption>{/if}
    {@render children()}
  </table>
</div>
