<!-- @component A customer's page. Other kits add to it with slots. -->
<script lang="ts">
  import Archive from "@lucide/svelte/icons/archive";
  import ArchiveRestore from "@lucide/svelte/icons/archive-restore";
  import Download from "@lucide/svelte/icons/download";
  import Pencil from "@lucide/svelte/icons/pencil";
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Aside from "../tegel/ui/Aside.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import Menu from "../tegel/ui/Menu.svelte";
  import MenuItem from "../tegel/ui/MenuItem.svelte";
  import Notice from "../tegel/ui/Notice.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { go, link, msg, Slot, t, title, workspace } from "../workspace";
  import { api, download } from "./api";
  import Contacts from "./Contacts.svelte";
  import CustomerDialog from "./CustomerDialog.svelte";
  import CustomerFacts from "./CustomerFacts.svelte";

  let { id }: { id: string } = $props();

  const page = new Load(() => api.get(id));
  const c = $derived(page.data);
  title(() => c?.name);
  const edit = $derived(workspace.can("customers.edit"));
  const erase = $derived(workspace.can("customers.erase"));
  let editing = $state(false);

  const change = new Action();
  async function run(what: () => Promise<unknown>) {
    const done = await change.run(what);
    if (!done && change.error) toast.bad(change.error);
    return done;
  }
  async function archive(archived: boolean) {
    const done = await run(async () => {
      await api.archive(id, archived);
      await page.reload();
    });
    if (done) toast.ok(archived ? t("Archived") : t("Back among your customers"), archived ? { label: t("Undo"), run: () => void archive(false) } : undefined);
  }
  async function remove(name: string) {
    const text = t("The customer and everything about it is deleted for good. To only hide it, archive it instead.");
    if (!(await confirm({ title: t("Erase {name}?", { name }), text, action: t("Erase"), danger: true }))) return;
    if (!(await run(() => api.erase(id)))) return;
    toast.ok(t("Erased"));
    go("customers");
  }
</script>

{#snippet dots()}<Icon name="more" />{/snippet}

{#if c}
  <div class="ui-stack">
    <PageHead title={c.name} sub={[c.city, c.kind === "person" ? t(msg("Person", "a kind of customer")) : t("Company")].filter(Boolean).join(" · ")} back={{ href: link("customers"), label: t("Customers") }}>
      <Slot name="customer.actions" props={{ customer: c }} />
      {#if edit}<Button onclick={() => { editing = true; }}><Pencil class="ui-icon" />{t("Edit")}</Button>{/if}
      {#if edit || erase}
        <Menu button={dots} label={t("More")} variant="ghost" square align="end">
          {#if edit}<MenuItem icon={c.archived ? ArchiveRestore : Archive} onclick={() => void archive(!c.archived)}>{c.archived ? t("Bring back") : t("Archive")}</MenuItem>{/if}
          {#if erase}
            <MenuItem icon={Download} onclick={() => void run(() => download(id))}>{t("Download everything about them")}</MenuItem>
            <MenuItem icon={Trash2} danger onclick={() => void remove(c.name)}>{t("Erase")}</MenuItem>
          {/if}
        </Menu>
      {/if}
    </PageHead>
    {#if c.archived}
      <Notice>
        {t("This customer is archived and left out of lists and searches.")}
        {#if edit}<div><Button small onclick={() => void archive(false)}>{t("Bring back")}</Button></div>{/if}
      </Notice>
    {/if}
    <Aside>
      <Slot name="customer.main" props={{ customer: c }} />
      <Slot name="customer.end" props={{ customer: c }} />
      {#snippet side()}
        <CustomerFacts customer={c} />
        <Contacts customer={c} {edit} {erase} reload={page.reload} />
      {/snippet}
    </Aside>
  </div>
  {#if editing}<CustomerDialog customer={c} onclose={() => { editing = false; }} onsaved={page.reload} />{/if}
{:else if page.error}
  <Empty title={t("The customer can't be shown")}>{page.error}</Empty>
{/if}
