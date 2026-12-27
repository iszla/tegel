<!-- @component The settings section for groups of fields, which can be restricted to some people. -->
<script lang="ts">
  import Lock from "@lucide/svelte/icons/lock";
  import Rows3 from "@lucide/svelte/icons/rows-3";
  import Button from "../tegel/ui/Button.svelte";
  import Checkbox from "../tegel/ui/Checkbox.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Dialog from "../tegel/ui/Dialog.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Menu from "../tegel/ui/Menu.svelte";
  import MenuItem from "../tegel/ui/MenuItem.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { t } from "../workspace";
  import { api, type FieldGroup } from "./api";
  import { attempt } from "./attempt";
  import FieldGroupAccess from "./FieldGroupAccess.svelte";
  import { forgetFields } from "./fields.svelte";

  const load = new Load(() => api.fieldGroups());
  let adding = $state(false);
  let form = $state({ name: "", restricted: true });
  let open = $state.raw<FieldGroup>();

  const change = async (what: Promise<unknown>) => {
    await what;
    forgetFields();
    await load.reload();
  };
  async function remove(g: FieldGroup) {
    if (await confirm({ title: t("Delete {name}?", { name: g.name }), action: t("Delete"), danger: true })) await attempt(() => change(api.deleteFieldGroup(g.id)));
  }
</script>

{#snippet dots()}<Icon name="more" />{/snippet}

<Section title={t("Field groups")} sub={t("Only those you choose see the fields of a restricted group. Everyone who sees a task sees its other fields.")}>
  {#snippet actions()}<Button variant="primary" onclick={() => { form = { name: "", restricted: true }; adding = true; }}><Icon name="plus" />{t("Add a group")}</Button>{/snippet}
  <Failure text={load.error} />
  {#if load.data?.length}
    <List label={t("Field groups")}>
      {#each load.data as g (g.id)}
        <ListItem title={g.name} sub={g.restricted ? t("Restricted") : undefined} icon={g.restricted ? Lock : Rows3}>
          {#snippet after()}
            {#if g.restricted}<Button small onclick={() => { open = g; }}>{t("Who sees it")}</Button>{/if}
            <Menu button={dots} label={t("More for {name}", { name: g.name })} variant="ghost" square align="end">
              <MenuItem checked={g.restricted} onclick={() => void attempt(() => change(api.updateFieldGroup({ ...g, restricted: !g.restricted })))}>{t("Restricted")}</MenuItem>
              <MenuItem danger onclick={() => void remove(g)}>{t("Delete")}</MenuItem>
            </Menu>
          {/snippet}
        </ListItem>
      {/each}
    </List>
  {/if}
</Section>
<FormDialog bind:open={adding} size="sm" title={t("Add a group")} action={t("Add")} onsave={() => change(api.createFieldGroup(form.name.trim(), form.restricted))}>
  <Field label={t("Group name")}><Input bind:value={form.name} placeholder={t("Such as Economy")} required maxlength={60} autofocus autocomplete="off" /></Field>
  <Checkbox bind:checked={form.restricted}>{t("Restricted")}</Checkbox>
</FormDialog>
{#if open}<Dialog open size="sm" title={t("Who sees {name}", { name: open.name })} onclose={() => { open = undefined; }}><FieldGroupAccess group={open.id} /></Dialog>{/if}
