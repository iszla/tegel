<!-- @component The people to talk to at a customer. -->
<script lang="ts">
  import Download from "@lucide/svelte/icons/download";
  import Pencil from "@lucide/svelte/icons/pencil";
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Avatar from "../tegel/ui/Avatar.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Action } from "../tegel/ui/load.svelte";
  import Menu from "../tegel/ui/Menu.svelte";
  import MenuItem from "../tegel/ui/MenuItem.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import { t } from "../workspace";
  import { api, download, phone, type Contact, type Customer } from "./api";

  let { customer, edit, erase, reload }: { customer: Customer; edit: boolean; erase: boolean; reload: () => Promise<void> } = $props();

  let editing = $state<Contact>();
  const change = new Action();

  async function save() {
    await api.saveContact(customer.id, $state.snapshot(editing!));
    await reload();
  }
  async function remove(p: Contact) {
    if (!(await confirm({ title: t("Remove {name}?", { name: p.name }), text: t("Their contact details are deleted for good."), action: t("Remove"), danger: true }))) return;
    await change.run(async () => {
      await api.eraseContact(customer.id, p.id ?? "");
      await reload();
    });
  }
</script>

{#snippet dots()}<Icon name="more" />{/snippet}
{#snippet add()}<Button small onclick={() => { editing = { name: "", title: "", email: "", phone: "" }; }}><Icon name="plus" />{t("Add")}</Button>{/snippet}

{#if customer.kind === "company" || customer.contacts.length}
  <Section title={t("Contact people")} actions={edit ? add : undefined}>
    {#if customer.contacts.length}
      <List label={t("Contact people")}>
        {#each customer.contacts as p (p.id)}
          <ListItem title={p.name}>
            {#snippet before()}<Avatar id={p.id ?? ""} name={p.name} />{/snippet}
            {#snippet sub()}
              {#if p.title}<span>{p.title}</span>{/if}
              {#if p.email}<a class="ui-link" href={`mailto:${p.email}`}>{p.email}</a>{/if}
              {#if p.phone}<a class="ui-link" href={phone(p.phone)}>{p.phone}</a>{/if}
            {/snippet}
            {#snippet after()}
              {#if edit || erase}
                <Menu button={dots} label={t("More about {name}", { name: p.name })} variant="ghost" square align="end">
                  {#if edit}<MenuItem icon={Pencil} onclick={() => { editing = { ...p }; }}>{t("Edit")}</MenuItem>{/if}
                  {#if erase}<MenuItem icon={Download} onclick={() => void change.run(() => download(customer.id, p.id))}>{t("Download everything about them")}</MenuItem>{/if}
                  {#if edit}<MenuItem icon={Trash2} danger onclick={() => void remove(p)}>{t("Remove")}</MenuItem>{/if}
                </Menu>
              {/if}
            {/snippet}
          </ListItem>
        {/each}
      </List>
    {:else}<p class="ui-muted">{t("Nobody yet.")}</p>{/if}
    <Failure text={change.error} />
  </Section>
{/if}

{#if editing}
  <FormDialog open title={editing.id ? customer.contacts.find((p) => p.id === editing?.id)?.name ?? "" : t("New contact person")} onsave={save} onclose={() => { editing = undefined; }}>
    <Field label={t("Name")}><Input bind:value={editing.name} maxlength={200} required autocomplete="off" /></Field>
    <Field label={t("Title or role")}><Input bind:value={editing.title} maxlength={200} autocomplete="off" /></Field>
    <div class="ui-fields">
      <Field label={t("Email")}><Input bind:value={editing.email} type="email" autocomplete="off" /></Field>
      <Field label={t("Phone")}><Input bind:value={editing.phone} type="tel" autocomplete="off" /></Field>
    </div>
  </FormDialog>
{/if}
