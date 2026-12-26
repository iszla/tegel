<!-- @component Chooses a customer by part of the name. `value` is the customer's id, and `text` its name when it has one from the start. -->
<script lang="ts">
  import type { HTMLInputAttributes } from "svelte/elements";
  import Combobox from "../tegel/ui/Combobox.svelte";
  import { t } from "../workspace";
  import { api } from "./api";

  let { value = $bindable(""), text, onchange, ...rest }: { value?: string; text?: string; onchange?: (id: string) => void } & Omit<HTMLInputAttributes, "value" | "onchange" | "type"> = $props();

  const search = async (q: string) => (await api.list({ q: q.trim() }, 0, 8)).customers.map((c) => ({ value: c.id, label: c.name, hint: c.city }));
</script>

<Combobox bind:value {text} {search} {onchange} placeholder={t("Write a name")} {...rest} />
