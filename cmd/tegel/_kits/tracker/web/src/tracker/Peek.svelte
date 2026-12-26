<!-- @component The task in the address, ?task=BE-12, beside the list or the board. That stays in use: another task opens in its place. -->
<script lang="ts">
  import Maximize2 from "@lucide/svelte/icons/maximize-2";
  import Button from "../tegel/ui/Button.svelte";
  import Panel from "../tegel/ui/Panel.svelte";
  import { t } from "../workspace";
  import { closePeek, peeked, taskLink } from "./nav";
  import TaskDetail from "./TaskDetail.svelte";
</script>

{#if peeked()}
  <Panel title={t("Task {key}", { key: peeked() })} onclose={closePeek}>
    {#snippet head()}<Button small variant="ghost" href={taskLink(peeked())}><Maximize2 class="ui-icon" />{t("Open as full page")}</Button>{/snippet}
    {#key peeked()}<TaskDetail key={peeked()} panel />{/key}
  </Panel>
{/if}
