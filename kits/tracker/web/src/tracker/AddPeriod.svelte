<!-- @component Adds the period after the last one: by default as long as that, from the day after it. The first period can start on any day. -->
<script lang="ts">
  import DateInput from "../tegel/ui/DateInput.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { isoDay, t } from "../workspace";
  import { api, type Period } from "./api";
  import { addDays, DAY, utc } from "./days";
  import { periods } from "./lists.svelte";

  let { last, onclose, onadded }: { last?: Period; onclose: () => void; onadded: () => Promise<unknown> } = $props();

  let name = $state("");
  let start = $derived(last ? addDays(last.end, 1) : isoDay());
  let end = $derived(addDays(start, last ? (utc(last.end) - utc(last.start)) / DAY : 90));

  async function add() {
    await api.createPeriod({ name: name.trim(), start, end });
    await Promise.all([periods.reload(), onadded()]);
  }
</script>

<FormDialog open size="sm" title={t("Add a period")} action={t("Add period")} onsave={add} {onclose}>
  <Field label={t("Period name")}><Input bind:value={name} placeholder={t("Name, such as Q1 2027")} required maxlength={100} autofocus autocomplete="off" /></Field>
  <div class="ui-fields">
    <Field label={t("First day")} help={last ? t("The day after the last period") : undefined}><DateInput bind:value={start} required disabled={!!last} /></Field>
    <Field label={t("Last day")}><DateInput bind:value={end} min={start} required /></Field>
  </div>
</FormDialog>
