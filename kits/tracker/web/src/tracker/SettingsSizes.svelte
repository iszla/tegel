<!-- @component The settings section for the sizes of tasks, and what they are worth. -->
<script lang="ts">
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Button from "../tegel/ui/Button.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import NumberInput from "../tegel/ui/NumberInput.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import { t } from "../workspace";
  import { api } from "./api";
  import { attempt } from "./attempt";
  import { catalog } from "./catalog.svelte";
  import InPlace from "./InPlace.svelte";

  let adding = $state(false);
  let id = $state("");
  let value = $state<number>();

  const change = async (what: Promise<unknown>) => {
    await what;
    await catalog.reload();
  };
</script>

<Section title={t("Sizes")} sub={t("What each size is worth in points, so that projects with sizes and projects with points can be added up. A change counts for every task of that size from now on.")}>
  {#snippet actions()}<Button variant="primary" onclick={() => { id = ""; value = undefined; adding = true; }}><Icon name="plus" />{t("Add a size")}</Button>{/snippet}
  <Table label={t("Sizes")}>
    <thead><tr><th>{t("Size")}</th><th>{t("Points")}</th><th><span class="ui-hidden">{t("Delete")}</span></th></tr></thead>
    <tbody>
      {#each catalog.sizes as s (s.id)}
        <tr>
          <td>{s.id}</td>
          <td><InPlace label={t("{id} points", { id: s.id })} kind="number" required value={String(s.value)} onsave={(next) => attempt(() => change(api.putSize(s.id, Number(next))))} /></td>
          <td class="ui-tight"><Button square variant="ghost" aria-label={t("Delete {name}", { name: s.id })} onclick={() => void attempt(() => change(api.deleteSize(s.id)))}><Trash2 class="ui-icon" /></Button></td>
        </tr>
      {/each}
    </tbody>
  </Table>
</Section>
<FormDialog bind:open={adding} size="sm" title={t("Add a size")} action={t("Add")} onsave={() => change(api.putSize(id.toUpperCase(), value ?? 0))}>
  <Field label={t("Size")}><Input bind:value={id} placeholder="XXL" required pattern="[A-Za-z0-9]&#123;1,8&#125;" autofocus autocomplete="off" /></Field>
  <Field label={t("Points")}><NumberInput bind:value={value} min={0} required /></Field>
</FormDialog>
