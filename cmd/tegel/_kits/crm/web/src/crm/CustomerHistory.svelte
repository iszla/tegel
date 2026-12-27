<!-- @component The timeline, last on a customer's page: it has no end. -->
<script lang="ts">
  import type { Customer } from "../customers";
  import Section from "../tegel/ui/Section.svelte";
  import { t } from "../workspace";
  import History from "./History.svelte";

  let { customer }: { customer: Customer } = $props();
</script>

<Section title={t("Timeline")}><History customer={customer.id} /></Section>
