<!-- @component The settings section for the statuses, which all projects share. -->
<script lang="ts">
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Button from "../tegel/ui/Button.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import { t } from "../workspace";
  import { api, newStatusId, type Category, type Status } from "./api";
  import { attempt } from "./attempt";
  import { catalog } from "./catalog.svelte";
  import InPlace from "./InPlace.svelte";
  import StatusIcon from "./StatusIcon.svelte";
  import { categories, categoryOptions } from "./words";

  let adding = $state(false);
  let name = $state("");
  let category = $state<Category>("todo");

  const save = async (status: Status) => {
    await api.putStatus(status);
    await catalog.reload();
  };
  async function count(s: Status, next: Category) {
    const ok = await confirm({
      title: t("Change what a status counts as"),
      text: `${t("“{name}” changes from “{before}” to “{after}”", { name: s.name, before: t(categories[s.category]), after: t(categories[next]) })}. ${t("All its tasks, from now on. Reports about the past stay as they are.")}`,
      action: t("Change"),
    });
    if (ok) await attempt(() => save({ ...s, category: next }));
  }
  async function remove(s: Status) {
    if (!(await confirm({ title: t("Delete {name}?", { name: s.name }), action: t("Delete"), danger: true }))) return;
    await attempt(async () => {
      await api.deleteStatus(s.id);
      await catalog.reload();
    });
  }
</script>

<Section title={t("Statuses")} sub={t("All projects have the same statuses. What each counts as is what progress and reports go by, and several can count as the same. Boards choose their own columns.")}>
  {#snippet actions()}<Button variant="primary" onclick={() => { name = ""; category = "todo"; adding = true; }}><Icon name="plus" />{t("New status")}</Button>{/snippet}
  <Table label={t("Statuses")}>
    <thead><tr><th>{t("Status")}</th><th>{t("Counts as")}</th><th><span class="ui-hidden">{t("Delete")}</span></th></tr></thead>
    <tbody>
      {#each catalog.statuses as s (s.id)}
        <tr>
          <td><span class="name"><StatusIcon category={s.category} /><InPlace label={t("Name of {name}", { name: s.name })} value={s.name} required onsave={(name) => attempt(() => save({ ...s, name }))} /></span></td>
          <td class="counts"><Select aria-label={t("What {name} counts as", { name: s.name })} bind:value={() => s.category, (next) => void count(s, next)} options={categoryOptions()} /></td>
          <td class="ui-tight"><Button square variant="ghost" aria-label={t("Delete {name}", { name: s.name })} onclick={() => void remove(s)}><Trash2 class="ui-icon" /></Button></td>
        </tr>
      {/each}
    </tbody>
  </Table>
</Section>
<FormDialog bind:open={adding} size="sm" title={t("New status")} action={t("Add")} onsave={() => save({ id: newStatusId(name, catalog.statuses), name: name.trim(), category })}>
  <Field label={t("Status name")}><Input bind:value={name} placeholder={t("Name, such as In review")} required maxlength={60} autofocus autocomplete="off" /></Field>
  <Field label={t("Counts as")}><Select bind:value={category} options={categoryOptions()} /></Field>
</FormDialog>

<style>
  .name {
    display: flex;
    align-items: center;
    gap: 1rem;
  }
  .counts {
    min-width: 10rem;
  }
</style>
