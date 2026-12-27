<!-- @component A task on its own page. -->
<script lang="ts">
  import { title } from "../workspace";
  import Keys from "./Keys.svelte";
  import TaskDetail from "./TaskDetail.svelte";

  let { key }: { key: string } = $props();

  const shown = $derived(key.toUpperCase());
  title(() => shown);
</script>

<div class="ui-stack"><TaskDetail key={shown} /></div>
<Keys />
