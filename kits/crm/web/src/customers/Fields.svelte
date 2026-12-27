<!-- @component The settings section for the company's own fields. -->
<script lang="ts">
  import Pencil from "@lucide/svelte/icons/pencil";
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Button from "../tegel/ui/Button.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import SortableList from "../tegel/ui/SortableList.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import Textarea from "../tegel/ui/Textarea.svelte";
  import { msg, t } from "../workspace";
  import { api, type OwnField } from "./api";

  const load = new Load(api.fields);
  const fields = $derived(load.data ?? []);
  const change = new Action();
  const kinds = $derived<Record<OwnField["kind"], string>>({ text: t("Text"), number: t(msg("Number", "a kind of field")), date: t("Date"), choice: t("Choice") });
  async function save(next: OwnField[]) {
    await api.setFields(next);
    await load.reload();
  }

  let editing = $state<{ id: string; kind: OwnField["kind"]; name: string; choices: string }>();
  async function saveOne() {
    const { choices, ...rest } = $state.snapshot(editing!);
    const field = { ...rest, choices: rest.kind === "choice" ? choices.split("\n") : [] };
    await save(field.id ? fields.map((f) => (f.id === field.id ? field : f)) : [...fields, field]);
  }
  async function remove(field: OwnField) {
    if (!(await confirm({ title: t("Remove {name}?", { name: field.name }), text: t("What is written in it is deleted from every customer."), action: t("Remove"), danger: true }))) return;
    await change.run(() => save(fields.filter((f) => f.id !== field.id)));
  }
</script>

<Section title={t("Customer fields")} sub={t("Your own fields show on every customer, and can be imported and exported.")}>
  {#if fields.length}
    <SortableList items={fields} key={(f) => f.id} name={(f) => f.name} onreorder={(next) => void change.run(() => save(next))}>
      {#snippet children(f)}
        <div class="row">
          <span class="name">{f.name}</span>
          <Tag text={kinds[f.kind]} />
          <Button variant="ghost" square aria-label={t("Edit {name}", { name: f.name })} onclick={() => { editing = { ...f, choices: f.choices.join("\n") }; }}><Pencil class="ui-icon" /></Button>
          <Button variant="ghost" square aria-label={t("Remove {name}", { name: f.name })} onclick={() => void remove(f)}><Trash2 class="ui-icon" /></Button>
        </div>
      {/snippet}
    </SortableList>
  {:else if load.data}<Empty title={t("No fields of your own yet")} />{/if}
  <Failure text={change.error ?? load.error} />
  <div><Button onclick={() => { editing = { id: "", name: "", kind: "text", choices: "" }; }}><Icon name="plus" />{t("Add a field")}</Button></div>
</Section>

{#if editing}
  <FormDialog open title={fields.find((f) => f.id === editing?.id)?.name ?? t("New field")} onsave={saveOne} onclose={() => { editing = undefined; }}>
    <Field label={t("Name")}><Input bind:value={editing.name} maxlength={60} required autocomplete="off" /></Field>
    <Field label={t("Type")} help={editing.id ? t("A field keeps its type.") : undefined}>
      <Select bind:value={editing.kind} disabled={Boolean(editing.id)} options={Object.entries(kinds).map(([value, label]) => ({ value: value as OwnField["kind"], label }))} />
    </Field>
    {#if editing.kind === "choice"}
      <Field label={t("Choices")} help={t("One on each line.")}><Textarea bind:value={editing.choices} rows={5} required /></Field>
    {/if}
  </FormDialog>
{/if}

<style>
  .row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }
  .name {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }
</style>
