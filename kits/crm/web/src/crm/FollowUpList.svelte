<!-- @component Follow-ups to tick off. `where` shows the customer, `deals` the deal and `who` whose it is. -->
<script lang="ts">
  import Pencil from "@lucide/svelte/icons/pencil";
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Avatar from "../tegel/ui/Avatar.svelte";
  import Checkbox from "../tegel/ui/Checkbox.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import Menu from "../tegel/ui/Menu.svelte";
  import MenuItem from "../tegel/ui/MenuItem.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { daysFromNow, format, link, People, t, workspace } from "../workspace";
  import { api, type FollowUp } from "./api";
  import FollowUpDialog from "./FollowUpDialog.svelte";
  import { near } from "./words";

  let { label, list, where = true, deals = true, who = true, changed }: { label: string; list: FollowUp[]; where?: boolean; deals?: boolean; who?: boolean; changed: () => void } = $props();

  const people = new People();
  const edit = $derived(workspace.can("crm.edit"));
  let editing = $state.raw<FollowUp>();

  async function setDone(f: FollowUp, done: boolean) {
    try {
      await api.setDone(f.id, done);
      if (done) toast.ok(t("Done: {what}", { what: f.what }), { label: t("Undo"), run: () => void setDone(f, false) });
    } catch (e) {
      toast.bad((e as Error).message);
    }
    changed();
  }
  async function remove(f: FollowUp) {
    try {
      await api.deleteFollowUp(f.id);
      toast.ok(t("Deleted"));
    } catch (e) {
      toast.bad((e as Error).message);
    }
    changed();
  }
</script>

{#snippet dots()}<Icon name="more" />{/snippet}

<List {label}>
  {#each list as f (f.id)}
    <ListItem title={f.what}>
      {#snippet before()}{#if edit}<Checkbox checked={Boolean(f.done)} aria-label={t("Done: {what}", { what: f.what })} onchange={() => void setDone(f, !f.done)} />{/if}{/snippet}
      {#snippet sub()}
        {#if where}<a class="ui-link" href={link(`customers/${f.customer}`)}>{f.customerName}</a>{/if}
        {#if deals && f.deal}<a class="ui-link" href={link(`deals?deal=${f.deal}`)}>{f.dealName}</a>{/if}
      {/snippet}
      {#snippet after()}
        <span class={!f.done && daysFromNow(f.due) < 0 ? "late" : "ui-muted"} title={format.date(f.due)}>{near(f.due)}</span>
        {#if who}<Avatar id={f.person} name={people.name(f.person)} alone />{/if}
        {#if edit}
          <Menu button={dots} label={t("More about {name}", { name: f.what })} variant="ghost" square align="end">
            <MenuItem icon={Pencil} onclick={() => { editing = f; }}>{t("Change")}</MenuItem>
            <MenuItem icon={Trash2} danger onclick={() => void remove(f)}>{t("Delete")}</MenuItem>
          </Menu>
        {/if}
      {/snippet}
    </ListItem>
  {/each}
</List>
{#if editing}<FollowUpDialog followUp={editing} onclose={() => { editing = undefined; }} onsaved={changed} />{/if}

<style>
  .late {
    color: var(--bad);
    font-weight: 500;
  }
</style>
