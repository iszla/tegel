<!-- @component A column in the list of customers: the value of their open deals. -->
<script lang="ts">
  import type { Customer } from "../customers";
  import { Load } from "../tegel/ui/load.svelte";
  import { format } from "../workspace";
  import { api } from "./api";

  let { customer }: { customer: Customer } = $props();

  const about = new Load(() => api.about(customer.id));
</script>

{Object.entries(about.data?.open ?? {}).map(([currency, value]) => format.money(value, currency)).join(" + ")}
