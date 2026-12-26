<!-- @component Who a task is given to: their initials, or an empty ring for nobody. `named` writes the name too. -->
<script lang="ts">
  import Avatar from "../tegel/ui/Avatar.svelte";
  import { t } from "../workspace";
  import { nameOf } from "./names.svelte";

  let { id, named = false, size = "sm" }: { id: string; named?: boolean; size?: "sm" | "md" } = $props();
</script>

<span class="face">
  {#if id}
    <Avatar {id} name={nameOf(id)} {size} alone={!named} />{#if named}{nameOf(id)}{/if}
  {:else if named}
    <span class="ui-muted">{t("Nobody")}</span>
  {:else}
    <span class="nobody" title={t("Unassigned")} role="img" aria-label={t("Unassigned")}></span>
  {/if}
</span>

<style>
  .face {
    display: inline-flex;
    align-items: center;
    vertical-align: middle;
    gap: 0.4rem;
  }
  .nobody {
    width: 1.5rem;
    height: 1.5rem;
    border: 1.5px dashed var(--line-strong);
    border-radius: 50%;
  }
</style>
