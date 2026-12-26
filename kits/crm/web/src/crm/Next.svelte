<!-- @component The line about what happens next with a deal. -->
<script lang="ts">
  import CalendarCheck from "@lucide/svelte/icons/calendar-check";
  import { daysFromNow, t } from "../workspace";
  import type { FollowUp } from "./api";
  import { near } from "./words";

  let { next, more }: { next?: FollowUp; more: number } = $props();
</script>

<span class={["next", !next && "none", next && daysFromNow(next.due) < 0 && "late"]}>
  <CalendarCheck class="ui-icon" aria-hidden="true" />
  <span class="what">{next ? `${near(next.due)}: ${next.what}` : t("Nothing planned")}</span>
  {#if more > 0}<span>+{more}</span>{/if}
</span>

<style>
  .next {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    min-width: 0;
    color: var(--ink-2);
    font-size: var(--ui-small);
    font-weight: 400;
  }
  .none {
    color: var(--muted);
  }
  .late {
    color: var(--bad);
    font-weight: 500;
  }
  .what {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
