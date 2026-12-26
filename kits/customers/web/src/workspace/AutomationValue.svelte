<!-- @component The control for one value of an automation. `refs` are the record's own values it can be instead. -->
<script lang="ts">
  import DateInput from "../tegel/ui/DateInput.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import type { Member } from "./api";
  import AmountInput from "./AmountInput.svelte";
  import { CENTS, type FormField } from "./automations";
  import { t } from "./language.svelte";

  let { field, value = $bindable(), label, refs = [], members }: {
    field: FormField;
    value: string;
    /** For one that isn't in a Field. */
    label?: string;
    refs?: FormField[];
    members: Member[];
  } = $props();

  const choices = $derived(
    field.kind === "person" ? members.filter((m) => m.name).map((m) => ({ value: m.id, label: m.name })) : field.kind === "choice" ? field.options.map((o) => ({ value: o.id, label: o.name })) : undefined,
  );
  const options = $derived.by(() => {
    const all = [...refs.map((r) => ({ value: `{${r.id}}`, label: r.ref })), ...(choices ?? [])];
    if (value && !all.some((o) => o.value === value)) all.unshift({ value, label: t("No longer there") });
    if (!value || !field.required) all.unshift({ value: "", label: field.required || label ? t("Choose…") : "–" });
    return all;
  });
</script>

{#if choices}
  <Select aria-label={label} bind:value {options} />
{:else if field.kind === "money"}
  <AmountInput aria-label={label} currency={CENTS} bind:value={() => (value ? Number(value) : undefined), (amount) => { value = amount === undefined ? "" : String(amount); }} />
{:else if field.kind === "date"}
  <DateInput aria-label={label} bind:value />
{:else}
  <Input aria-label={label} type={field.kind === "number" ? "number" : "text"} step="any" autocomplete="off" maxlength={1000} bind:value={() => value, (text) => { value = String(text ?? ""); }} />
{/if}
