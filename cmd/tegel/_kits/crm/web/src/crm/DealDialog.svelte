<!-- @component Adds a deal, or changes the one given. -->
<script lang="ts">
  import { untrack } from "svelte";
  import { CustomerPick } from "../customers";
  import DateInput from "../tegel/ui/DateInput.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { format, go, MemberSelect, parseMoney, t, workspace } from "../workspace";
  import { api, type Deal } from "./api";

  let { deal, customer, onclose, onsaved }: { deal?: Deal; customer?: { id: string; name: string }; onclose: () => void; onsaved?: () => void } = $props();

  const setup = new Load(api.setup);
  const form = $state(
    untrack(() => ({
      customer: customer?.id ?? "",
      name: deal?.name ?? "",
      value: deal ? format.amount(deal.value, deal.currency) : "",
      currency: deal?.currency,
      closes: deal?.closes ?? "",
      stage: undefined as string | undefined,
      owner: deal?.owner ?? workspace.me.id,
    })),
  );

  async function save() {
    const currency = (form.currency ?? setup.data!.currency).trim().toUpperCase();
    if (!/^[A-Z]{3}$/.test(currency)) throw new Error(t("The currency must be three letters, such as SEK."));
    const value = form.value.trim() ? parseMoney(form.value, currency) : 0;
    if (value === null) throw new Error(t("Write the value as a number, such as 12 500."));
    const body = { name: form.name.trim(), value, currency, closes: form.closes, owner: form.owner };
    if (deal) {
      await api.updateDeal(deal.id, { ...body, version: deal.version });
      toast.ok(t("Saved"));
    } else {
      if (!form.customer) throw new Error(t("Choose a customer."));
      const { id } = await api.createDeal({ ...body, customer: form.customer, stage: form.stage ?? setup.data!.stages[0]?.id });
      toast.ok(t("Deal added"));
      if (!onsaved) go(`deals?deal=${id}`);
    }
    onsaved?.();
  }
</script>

{#if setup.data}
  {const { stages, currency } = $derived(setup.data)}
  <FormDialog open title={deal ? t("Change deal") : t("New deal")} onsave={save} {onclose}>
    {#if customer}<p class="ui-muted">{customer.name}</p>
    {:else if !deal}<Field label={t("Customer")}><CustomerPick bind:value={form.customer} autofocus /></Field>{/if}
    <Field label={t("What")} help={t("What it is about, such as “New windows”.")}><Input bind:value={form.name} maxlength={200} required autofocus={Boolean(deal || customer)} autocomplete="off" /></Field>
    <div class="ui-fields">
      <Field label={t("Value without VAT")}><Input bind:value={form.value} inputmode="decimal" autocomplete="off" /></Field>
      <Field label={t("Currency")}><Input bind:value={() => form.currency ?? currency, (value) => { form.currency = value; }} maxlength={3} autocomplete="off" /></Field>
      <Field label={t("Expected close")}><DateInput bind:value={form.closes} /></Field>
      {#if !deal}
        <Field label={t("Stage")}><Select bind:value={() => form.stage ?? stages[0]?.id, (id) => { form.stage = id; }} options={stages.map((s) => ({ value: s.id, label: s.name }))} /></Field>
      {/if}
    </div>
    <Field label={t("Responsible")}><MemberSelect bind:value={form.owner} /></Field>
  </FormDialog>
{/if}
