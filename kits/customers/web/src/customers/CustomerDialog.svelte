<!-- @component Adds a customer, or changes the one given. -->
<script lang="ts">
  import { untrack } from "svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import Details from "../tegel/ui/Details.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Notice from "../tegel/ui/Notice.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import Textarea from "../tegel/ui/Textarea.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { go, languageName, link, MemberSelect, msg, t, workspace } from "../workspace";
  import { api, type Customer, type Like } from "./api";

  let { customer, onclose, onsaved }: { customer?: Customer; onclose: () => void; onsaved?: () => Promise<void> } = $props();

  const { me } = workspace;
  const fields = new Load(api.fields);
  let form = $state(
    untrack(() => ({
      kind: customer?.kind ?? "company",
      owner: customer ? customer.owner : me.id,
      name: customer?.name ?? "",
      number: customer?.number ?? "",
      vatNumber: customer?.vatNumber ?? "",
      email: customer?.email ?? "",
      phone: customer?.phone ?? "",
      website: customer?.website ?? "",
      address: customer?.address ?? "",
      postcode: customer?.postcode ?? "",
      city: customer?.city ?? "",
      country: customer?.country ?? "SE",
      language: customer?.language ?? "",
      tags: customer?.tags.join(", ") ?? "",
      values: { ...customer?.values } as Record<string, string>,
    })),
  );
  const person = $derived(form.kind === "person");

  // Customers with the same name, number or email, while a new one is written.
  let same = $state.raw<Like[]>([]);
  const first = $state.snapshot(form);
  $effect(() => {
    const { name, number, email } = form;
    if ((name === first.name && number === first.number && email === first.email) || !(name + number + email).trim()) {
      same = [];
      return;
    }
    let current = true;
    const wait = window.setTimeout(async () => {
      const found = await api.like({ name, number, email }).catch(() => []); // only a hint
      if (current) same = found.filter((c) => c.id !== customer?.id);
    }, 300);
    return () => {
      current = false;
      window.clearTimeout(wait);
    };
  });

  async function save() {
    const { values, tags, number, vatNumber, ...rest } = $state.snapshot(form);
    const body = {
      ...rest,
      // What isn't on the form for a person is kept out.
      number: person ? "" : number,
      vatNumber: person ? "" : vatNumber,
      tags: tags.split(","),
      values: Object.fromEntries(Object.entries(values).filter(([id, value]) => value.trim() && fields.data?.some((f) => f.id === id))),
    };
    if (customer) {
      await api.update(customer.id, { ...body, version: customer.version });
      await onsaved?.();
      toast.ok(t("Saved"));
    } else {
      const { id } = await api.create(body);
      toast.ok(t("Customer added"));
      go(`customers/${id}`);
    }
  }
</script>

{#if fields.data}
  <FormDialog open size="lg" title={customer ? t("Edit customer") : t("New customer")} onsave={save} {onclose}>
    <Choice label={t("Type")} bind:value={form.kind} options={[{ value: "company", label: t("Company") }, { value: "person", label: t(msg("Person", "a kind of customer")) }]} />
    <Field label={t("Name")}><Input bind:value={form.name} required maxlength={200} autocomplete="off" /></Field>
    {#if same.length}
      <Notice tone="warn" role="status">
        {t("This looks like a customer you already have:")}
        {#each same as s, i (s.id)}{i ? ", " : " "}<a class="ui-link" href={link(`customers/${s.id}`)} target="_blank" rel="noreferrer">{s.name}</a>{s.archived ? ` (${t("archived")})` : ""}{/each}
      </Notice>
    {/if}
    {#if !person}
      <div class="ui-fields">
        <Field label={t("Company number")}><Input bind:value={form.number} placeholder="556000-0000" autocomplete="off" /></Field>
        <Field label={t("VAT number")}><Input bind:value={form.vatNumber} placeholder="SE556000000001" autocomplete="off" /></Field>
      </div>
    {/if}
    <div class="ui-fields">
      <Field label={t("Email")}><Input bind:value={form.email} type="email" autocomplete="off" /></Field>
      <Field label={t("Phone")}><Input bind:value={form.phone} type="tel" autocomplete="off" /></Field>
    </div>
    <Details label={t("More about the customer")} open={Boolean(customer)}>
      <Field label={t("Address")}><Textarea bind:value={form.address} rows={2} /></Field>
      <div class="ui-fields">
        <Field label={t("Postcode")}><Input bind:value={form.postcode} autocomplete="off" /></Field>
        <Field label={t("City")}><Input bind:value={form.city} autocomplete="off" /></Field>
        <Field label={t("Country (two letters)")}><Input bind:value={form.country} maxlength={2} autocomplete="off" /></Field>
        <Field label={t("Language for what they are sent")}>
          <Select bind:value={form.language} options={[{ value: "", label: t("The company's") }, ...me.languages.map((l) => ({ value: l, label: languageName(l) }))]} />
        </Field>
        <Field label={t("Website")}><Input bind:value={form.website} autocomplete="off" /></Field>
        <Field label={t("Responsible")}><MemberSelect bind:value={form.owner} none={t("Nobody")} /></Field>
      </div>
      <Field label={t("Tags")} help={t("Separate them with commas.")}><Input bind:value={form.tags} autocomplete="off" /></Field>
      {#each fields.data as f (f.id)}
        <Field label={f.name}>
          {#if f.kind === "choice"}
            <!-- A value that is no longer a choice stays until it is changed. -->
            <Select bind:value={() => form.values[f.id] ?? "", (value) => { form.values[f.id] = value ?? ""; }} options={["", ...new Set([...f.choices, form.values[f.id] ?? ""].filter(Boolean))].map((c) => ({ value: c, label: c }))} />
          {:else}
            <Input bind:value={() => form.values[f.id] ?? "", (value) => { form.values[f.id] = value; }} type={f.kind === "date" ? "date" : "text"} inputmode={f.kind === "number" ? "decimal" : undefined} autocomplete="off" />
          {/if}
        </Field>
      {/each}
    </Details>
  </FormDialog>
{/if}
