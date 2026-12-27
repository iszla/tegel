<!-- @component A column in the list of customers: when somebody last was in touch with them. -->
<script lang="ts">
  import type { Customer } from "../customers";
  import { Load } from "../tegel/ui/load.svelte";
  import { daysFromNow, format, t } from "../workspace";
  import { api } from "./api";
  import { upper } from "./words";

  let { customer }: { customer: Customer } = $props();

  const about = new Load(() => api.about(customer.id));
  const last = $derived(about.data?.lastContact);
</script>

{#if about.data}<span class="ui-muted">{!last ? t("Never") : daysFromNow(last) > -7 ? upper(format.ago(last)) : format.shortDate(last)}</span>{/if}
