<!-- @component A project's first letters, on a colour that is always its own. -->
<script lang="ts">
  import Avatar from "../tegel/ui/Avatar.svelte";
  import { catalog } from "./catalog.svelte";

  let { id }: { id: string } = $props();
</script>

<span class="mark" aria-hidden="true"><Avatar {id} name={catalog.project(id)?.key.slice(0, 2).split("").join(" ") ?? "?"} size="sm" /></span>

<style>
  .mark {
    display: contents;
  }
  .mark > :global(.ui-avatar) {
    border-radius: var(--radius-sm);
  }
</style>
