<!-- @component What kind of task it is, as a shape in its colour. A type somebody added has the shape of its level, in the colour it was given. -->
<script lang="ts" module>
  import Bug from "@lucide/svelte/icons/bug";
  import CornerDownRight from "@lucide/svelte/icons/corner-down-right";
  import Diamond from "@lucide/svelte/icons/diamond";
  import Layers from "@lucide/svelte/icons/layers";
  import SquareCheck from "@lucide/svelte/icons/square-check";

  const own = { initiative: Diamond, epic: Layers, task: SquareCheck, bug: Bug, subtask: CornerDownRight, "sub-task": CornerDownRight };
  const levels = [Diamond, Diamond, Layers, SquareCheck, CornerDownRight];
</script>

<script lang="ts">
  import { catalog } from "./catalog.svelte";

  let { id }: { id: string } = $props();

  const type = $derived(catalog.type(id));
  const Shape = $derived(own[id as keyof typeof own] ?? levels[Math.min(type?.level ?? 3, 4)]);
</script>

<span class="{id} type" style:--own={id in own ? undefined : type?.color || undefined} title={type?.name} role="img" aria-label={type?.name}><Shape class="ui-icon" /></span>

<style>
  .type {
    flex: none;
    color: var(--own, var(--icon));
  }
  .initiative {
    color: light-dark(#6e44d9, #a78bfa);
  }
  .epic {
    color: light-dark(#a1399e, #e07adb);
  }
  .task {
    color: light-dark(#2f6feb, #7ea6ff);
  }
  .bug {
    color: var(--bad);
  }
</style>
