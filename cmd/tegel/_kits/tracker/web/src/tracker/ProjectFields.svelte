<!-- @component A project's own fields. -->
<script lang="ts">
  import Lock from "@lucide/svelte/icons/lock";
  import Pencil from "@lucide/svelte/icons/pencil";
  import Button from "../tegel/ui/Button.svelte";
  import CheckboxGroup from "../tegel/ui/CheckboxGroup.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import FormField from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import Textarea from "../tegel/ui/Textarea.svelte";
  import { t } from "../workspace";
  import { api, type Field, type FieldKind, type Project } from "./api";
  import { attempt } from "./attempt";
  import { catalog } from "./catalog.svelte";
  import { forgetFields } from "./fields.svelte";
  import { kinds } from "./words";

  let { project }: { project: Project } = $props();

  const load = new Load(async () => {
    const [fields, groups] = await Promise.all([api.fields(project.id), api.fieldGroups()]);
    return { fields, groups };
  });
  const groups = $derived(load.data?.groups ?? []);
  const hasOptions = (kind: FieldKind) => kind === "select" || kind === "multi_select";
  const kindName = (id: FieldKind) => {
    const kind = kinds.find((k) => k.id === id);
    return kind ? t(kind.name) : id;
  };

  /** The field to change, or a new one. Its kind stays, as tasks have values of that kind. */
  let form = $state<{ field?: Field; name: string; kind: FieldKind; group: string; options: string; types: string[] }>();
  const edit = (field?: Field) => {
    form = { field, name: field?.name ?? "", kind: field?.kind ?? "text", group: field?.groupId ?? "", options: (field?.options ?? []).join("\n"), types: [...(field?.typeIds ?? [])] };
  };
  const changed = async () => {
    forgetFields();
    await load.reload();
  };
  async function save() {
    const { field, name, kind, group, options, types } = $state.snapshot(form!);
    const next: Field = {
      ...(field ?? { id: "", projectId: project.id }),
      name: name.trim(),
      kind,
      groupId: group,
      options: hasOptions(kind) ? options.split(/[,\n]/).map((o) => o.trim()).filter(Boolean) : undefined,
      typeIds: types.length ? types : undefined,
    };
    await (field ? api.updateField(next) : api.createField(project.id, next));
    await changed();
  }
  async function archive(field: Field) {
    if (!(await confirm({ title: t("Archive {key}?", { key: field.name }), action: t("Archive"), danger: true }))) return;
    await attempt(async () => {
      await api.archiveField(field.id);
      await changed();
    });
  }
</script>

<Section title={t("Custom fields")} sub={t("Fields belong to this project and can be limited to some types of tasks. Fields in a restricted group are only seen by those who may see the group.")}>
  {#snippet actions()}<Button variant="primary" onclick={() => edit()}><Icon name="plus" />{t("New field")}</Button>{/snippet}
  <Failure text={load.error} />
  {#if load.data?.fields.length}
    <Table label={t("Custom fields")}>
      <thead><tr><th>{t("Name")}</th><th>{t("Kind")}</th><th>{t("Types")}</th><th>{t("Group")}</th><th>{t("Options")}</th><th><span class="ui-hidden">{t("Change")}</span></th></tr></thead>
      <tbody>
        {#each load.data.fields as f (f.id)}
          {const group = $derived(groups.find((g) => g.id === f.groupId))}
          <tr>
            <td><b>{f.name}</b></td>
            <td>{kindName(f.kind)}</td>
            <td>{f.typeIds?.length ? f.typeIds.map((id) => catalog.type(id)?.name ?? id).join(", ") : t("All")}</td>
            <td>{#if group}<span class="ui-row">{#if group.restricted}<Lock class="ui-icon" aria-label={t("Restricted")} />{/if}{group.name}</span>{:else}<span class="ui-muted">{t("None")}</span>{/if}</td>
            <td>{(f.options ?? []).join(", ")}</td>
            <td class="ui-tight"><Button square variant="ghost" aria-label={t("Change {name}", { name: f.name })} onclick={() => edit(f)}><Pencil class="ui-icon" /></Button></td>
          </tr>
        {/each}
      </tbody>
    </Table>
  {:else if load.data}<p class="ui-muted">{t("No custom fields.")}</p>{/if}
</Section>
{#if form}
  {const field = $derived(form.field)}
  {#snippet extra()}{#if field}<Button variant="ghost" onclick={() => { form = undefined; void archive(field); }}>{t("Archive")}</Button>{/if}{/snippet}
  <FormDialog open title={field ? t("Change {name}", { name: field.name }) : t("New field")} action={field ? undefined : t("Add field")} onsave={save} onclose={() => { form = undefined; }} {extra}>
    <FormField label={t("Name")}><Input bind:value={form.name} required maxlength={60} autofocus autocomplete="off" /></FormField>
    <FormField label={t("Kind")}><Select bind:value={form.kind} disabled={!!field} options={kinds.map((k) => ({ value: k.id, label: t(k.name) }))} /></FormField>
    {#if hasOptions(form.kind)}<FormField label={t("Options")} help={t("One per line")}><Textarea bind:value={form.options} rows={4} required /></FormField>{/if}
    <CheckboxGroup row label={t("Types")} bind:value={form.types} options={catalog.types.map((x) => ({ value: x.id, label: x.name }))} />
    <p class="ui-muted">{t("None picked: every type")}</p>
    <FormField label={t("Group")}><Select bind:value={form.group} options={[{ value: "", label: t("None") }, ...groups.map((g) => ({ value: g.id, label: g.name }))]} /></FormField>
  </FormDialog>
{/if}
