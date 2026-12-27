<script lang="ts">
  import Avatar from "../tegel/ui/Avatar.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Combobox from "../tegel/ui/Combobox.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { api, type Member, type Role } from "./api";
  import { workspace } from "./current.svelte";
  import { t } from "./language.svelte";

  const admin = $derived(workspace.can("workspace.admin"));
  const roles = $derived<{ value: Role; label: string }[]>([
    { value: "owner", label: t("Owner") },
    { value: "staff", label: t("Staff") },
    { value: "accountant", label: t("Accountant") },
  ]);
  const members = new Load(api.members);
  const change = new Action();

  async function setRole(member: Member, role: Role) {
    await change.run(async () => {
      await api.setMember(member.id, role);
      if (member.id === workspace.me.id) await workspace.reload();
    });
    await members.reload();
  }
  async function remove(member: Member) {
    const text = t("They can no longer see anything of the company. What they have written stays.");
    if (!(await confirm({ title: t("Remove {name}?", { name: member.name }), text, action: t("Remove"), danger: true }))) return;
    await change.run(() => api.removeMember(member.id));
    await members.reload();
  }

  let adding = $state(false);
  let who = $state("");
  let role = $state<Role>("staff");
  const find = async (text: string) => (text.trim() ? (await api.findUsers(text)).map((p) => ({ value: p.id, label: p.name })) : []);
  async function add() {
    if (!who) throw new Error(t("Choose a person from the list."));
    await api.setMember(who, role);
    await members.reload();
  }
</script>

<div class="ui-stack">
  {#if members.data}
    <List label={t("Members")}>
      {#each members.data as member (member.id)}
        {const name = $derived(member.name || t("Former user"))}
        <ListItem title={name}>
          {#snippet before()}<Avatar id={member.id} {name} />{/snippet}
          {#snippet after()}
            {#if admin}
              <Select aria-label={t("Role of {name}", { name })} bind:value={() => member.role, (chosen) => void setRole(member, chosen as Role)} options={member.role ? roles : [{ value: "", label: t("No role") }, ...roles]} />
              <Button variant="ghost" square aria-label={t("Remove {name}", { name })} onclick={() => void remove(member)}><Icon name="x" /></Button>
            {:else}<Tag text={roles.find(({ value }) => value === member.role)?.label ?? t("No role")} />{/if}
          {/snippet}
        </ListItem>
      {/each}
    </List>
  {/if}
  <Failure text={change.error ?? members.error} />
  {#if admin}<Button onclick={() => { who = ""; role = "staff"; adding = true; }}><Icon name="plus" />{t("Add a member")}</Button>{/if}
</div>

<FormDialog bind:open={adding} title={t("Add a member")} action={t("Add")} onsave={add}>
  <Field label={t("Name")} help={t("Somebody who already has an account. If nobody is found, try the whole name.")}><Combobox bind:value={who} search={find} /></Field>
  <Field label={t("Role")}><Select bind:value={role} options={roles} /></Field>
</FormDialog>
