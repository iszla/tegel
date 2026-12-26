<!-- @component A project's own field of a task, to change. -->
<script lang="ts">
  import Checkbox from "../tegel/ui/Checkbox.svelte";
  import Fact from "../tegel/ui/Fact.svelte";
  import { t } from "../workspace";
  import type { Field } from "./api";
  import { findPeople } from "./choices";
  import Face from "./Face.svelte";
  import FactPick from "./FactPick.svelte";
  import FieldValue from "./FieldValue.svelte";
  import InPlace from "./InPlace.svelte";

  let { field, values, editable, onsave }: { field: Field; values: string[]; editable: boolean; onsave: (values: string[]) => Promise<unknown> } = $props();

  const one = $derived(values[0] ?? "");
  const options = $derived(field.options ?? []);
  const save = (value: string) => onsave(value ? [value] : []);
</script>

{#if editable && field.kind === "person"}
  <FactPick label={field.name} value={one} {editable} search={findPeople} onpick={save}><Face id={one} named /></FactPick>
{:else if editable && field.kind === "select"}
  <FactPick label={field.name} value={one} {editable} choices={[{ id: "", label: t("None") }, ...options.map((o) => ({ id: o, label: o }))]} onpick={save}>
    {#if one}{one}{:else}<span class="ui-muted">{t("None")}</span>{/if}
  </FactPick>
{:else}
  <Fact label={field.name}>
    {#if !editable}<FieldValue {field} {values} />
    {:else if field.kind === "multi_select"}
      <span class="ui-options">
        {#each options as option (option)}<Checkbox checked={values.includes(option)} onchange={() => onsave(values.includes(option) ? values.filter((v) => v !== option) : [...values, option])}>{option}</Checkbox>{/each}
      </span>
    {:else}<InPlace label={field.name} kind={field.kind === "number" || field.kind === "date" || field.kind === "url" ? field.kind : "text"} value={one} placeholder={t("None")} onsave={save} />{/if}
  </Fact>
{/if}
