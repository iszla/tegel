<!-- @component What a status counts as: a shape and a colour, so that it never depends on the colour alone. -->
<script lang="ts" module>
  import CircleCheck from "@lucide/svelte/icons/circle-check";
  import CircleDashed from "@lucide/svelte/icons/circle-dashed";
  import CircleMinus from "@lucide/svelte/icons/circle-minus";
  import Contrast from "@lucide/svelte/icons/contrast";

  export const statusShapes = { todo: CircleDashed, in_progress: Contrast, blocked: CircleMinus, done: CircleCheck };
</script>

<script lang="ts">
  import type { Category } from "./api";

  let { category, title }: { category: Category; title?: string } = $props();

  const Shape = $derived(statusShapes[category] ?? CircleDashed);
</script>

<span class="{category} status" {title}><Shape class="ui-icon" aria-hidden="true" /></span>

<style>
  .status {
    flex: none;
    color: var(--icon);
  }
  .in_progress {
    color: var(--accent-text);
  }
  .blocked {
    color: var(--bad);
  }
  .done {
    color: var(--ok);
  }
</style>
