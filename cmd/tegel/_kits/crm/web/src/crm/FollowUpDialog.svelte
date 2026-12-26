<!-- @component Adds a follow-up, or changes the one given. Without a deal or a customer it asks for one. -->
<script lang="ts">
  import { untrack } from "svelte";
  import { CustomerPick } from "../customers";
  import Choice from "../tegel/ui/Choice.svelte";
  import DateInput from "../tegel/ui/DateInput.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { isoDay, MemberSelect, t, workspace } from "../workspace";
  import { api, type FollowUp } from "./api";

  let { followUp, customer, deal, onclose, onsaved }: { followUp?: FollowUp; customer?: { id: string; name: string }; deal?: string; onclose: () => void; onsaved?: () => void } = $props();

  const form = $state(untrack(() => ({ customer: customer?.id ?? "", what: followUp?.what ?? "", due: followUp?.due ?? isoDay(1), person: followUp?.person ?? workspace.me.id })));
  const about = $derived(followUp ? followUp.dealName || followUp.customerName : customer?.name);

  async function save() {
    if (!followUp && !deal && !form.customer) throw new Error(t("Choose a customer."));
    await api.putFollowUp(followUp?.id, { deal, customer: form.customer || undefined, what: form.what, due: form.due, person: form.person });
    toast.ok(t("Saved"));
    onsaved?.();
  }
</script>

<FormDialog open title={followUp ? t("Change follow-up") : t("New follow-up")} onsave={save} {onclose}>
  {#if about}<p class="ui-muted">{about}</p>{/if}
  <Field label={t("What")}><Input bind:value={form.what} maxlength={300} required autofocus autocomplete="off" /></Field>
  {#if !followUp && !deal && !customer}<Field label={t("Customer")}><CustomerPick bind:value={form.customer} /></Field>{/if}
  <Field label={t("When")}><DateInput bind:value={form.due} required /></Field>
  <Choice label={t("Quick dates")} bind:value={form.due} options={[{ value: isoDay(0), label: t("Today") }, { value: isoDay(1), label: t("Tomorrow") }, { value: isoDay(7), label: t("In a week") }, { value: isoDay(30), label: t("In a month") }]} />
  <Field label={t("Who")}><MemberSelect bind:value={form.person} /></Field>
</FormDialog>
