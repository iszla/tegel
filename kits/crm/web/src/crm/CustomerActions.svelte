<!-- @component The CRM's buttons on a customer's page. What they save is announced live, which is how the rest of the page hears of it. -->
<script lang="ts">
  import CalendarCheck from "@lucide/svelte/icons/calendar-check";
  import Handshake from "@lucide/svelte/icons/handshake";
  import Mail from "@lucide/svelte/icons/mail";
  import type { Customer } from "../customers";
  import Button from "../tegel/ui/Button.svelte";
  import { t } from "../workspace";
  import DealDialog from "./DealDialog.svelte";
  import EmailDialog from "./EmailDialog.svelte";
  import FollowUpDialog from "./FollowUpDialog.svelte";

  let { customer }: { customer: Customer } = $props();

  let open = $state<"email" | "follow" | "deal">();
  const close = () => { open = undefined; };
</script>

<Button onclick={() => { open = "email"; }}><Mail class="ui-icon" />{t("Email")}</Button>
<Button onclick={() => { open = "follow"; }}><CalendarCheck class="ui-icon" />{t("Follow up")}</Button>
<Button variant="primary" onclick={() => { open = "deal"; }}><Handshake class="ui-icon" />{t("New deal")}</Button>
{#if open === "email"}<EmailDialog {customer} onclose={close} />{/if}
{#if open === "follow"}<FollowUpDialog {customer} onclose={close} />{/if}
{#if open === "deal"}<DealDialog {customer} onclose={close} onsaved={close} />{/if}
