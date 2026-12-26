<script lang="ts">
  import Building2 from "@lucide/svelte/icons/building-2";
  import Download from "@lucide/svelte/icons/download";
  import User from "@lucide/svelte/icons/user";
  import Avatar from "../tegel/ui/Avatar.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Checkbox from "../tegel/ui/Checkbox.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import DataTable, { type Column } from "../tegel/ui/DataTable.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import Pager from "../tegel/ui/Pager.svelte";
  import SearchInput from "../tegel/ui/SearchInput.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { format, link, MemberSelect, People, query, setQuery, slotParts, t, title, workspace } from "../workspace";
  import { api, exportUrl, PAGE, type Customer, type Filter } from "./api";
  import CustomerDialog from "./CustomerDialog.svelte";

  title(() => t("Customers"));
  const people = new People();
  const tags = new Load(api.tags);
  const filter = $derived<Filter>({
    q: query().get("q") ?? "",
    kind: (query().get("kind") as Filter["kind"]) ?? undefined,
    tag: query().get("tag") ?? "",
    owner: query().get("owner") ?? "",
    archived: query().has("archived"),
  });
  const offset = $derived(Number(query().get("from")) || 0);
  const page = new Load(() => api.list(filter, offset));
  const total = $derived(page.data?.total ?? 0);
  const limited = $derived(filter.q || filter.kind || filter.tag || filter.owner || filter.archived);
  const edit = $derived(workspace.can("customers.edit"));
  let adding = $state(false);
  // Every change of the filter starts from the first page.
  const choose = (change: Record<string, string>) => setQuery({ from: "", ...change });

  const slots = slotParts("customers.column");
  const columns = $derived<Column<Customer>[]>([
    { key: "name", label: t("Name"), cell: name, unsortable: true },
    { key: "city", label: t("City"), unsortable: true },
    { key: "tags", label: t("Tags"), cell: marks, unsortable: true },
    ...slots.map((part, i) => ({ key: `slot-${i}`, label: part.label ? t(part.label) : "", cell: slot, end: true, unsortable: true })),
    { key: "updated", label: t("Changed"), text: (c) => format.shortDate(c.updated), end: true, unsortable: true },
    { key: "owner", label: t("Responsible"), cell: owner, unsortable: true },
  ]);
</script>

{#snippet name(c: Customer)}
  {#if c.kind === "person"}<User class="ui-icon ui-muted" aria-hidden="true" />{:else}<Building2 class="ui-icon ui-muted" aria-hidden="true" />{/if}
  {c.name}
{/snippet}
{#snippet marks(c: Customer)}<span class="ui-row">{#each c.tags as tag (tag)}<Tag text={tag} />{/each}</span>{/snippet}
{#snippet slot(customer: Customer, column: Column<Customer>)}
  {const { Part } = $derived(slots[Number(column.key.slice(5))])}
  <Part {customer} />
{/snippet}
{#snippet owner(c: Customer)}{#if c.owner}<span class="ui-row"><Avatar id={c.owner} name={people.name(c.owner)} />{people.name(c.owner)}</span>{/if}{/snippet}
{#snippet add()}<Button variant="primary" onclick={() => { adding = true; }}><Icon name="plus" />{t("New customer")}</Button>{/snippet}

<div class="ui-stack">
  <PageHead title={t("Customers")} sub={page.data && t("{total, plural, one {# customer} other {# customers}}", { total })}>
    {#if edit}<Button href={link("customers/import")}><Icon name="upload" />{t("Import")}</Button>{/if}
    {#if total > 0}<Button href={exportUrl(filter)} download><Download class="ui-icon" />{t("Export")}</Button>{/if}
    {#if edit}{@render add()}{/if}
  </PageHead>
  <div class="ui-row">
    <div class="find"><SearchInput label={t("Find customers")} placeholder={t("Name, number, email…")} value={filter.q} onsearch={(q) => choose({ q: q.trim() })} /></div>
    <Choice label={t("Type")} value={filter.kind ?? ""} options={[{ value: "", label: t("All") }, { value: "company", label: t("Companies") }, { value: "person", label: t("Persons") }]} onchange={(kind) => choose({ kind })} />
    <div><MemberSelect aria-label={t("Responsible")} none={t("Everyone's")} bind:value={() => filter.owner, (id) => choose({ owner: id ?? "" })} /></div>
    {#if tags.data?.length || filter.tag}
      <div><Select aria-label={t("Tag")} bind:value={() => filter.tag, (tag) => choose({ tag: tag ?? "" })} options={[{ value: "", label: t("All tags") }, ...[...new Set([...(tags.data ?? []), filter.tag ?? ""])].filter(Boolean).map((tag) => ({ value: tag, label: tag }))]} /></div>
    {/if}
    <Checkbox bind:checked={() => filter.archived ?? false, (on) => choose({ archived: on ? "1" : "" })}>{t("Archived")}</Checkbox>
  </div>
  <Failure text={page.error} />
  {#if page.data && !total}
    <Empty title={limited ? t("No customers match") : t("No customers yet")} actions={!limited && edit ? add : undefined}>
      {#if !limited && edit}{t("Add the first one, or import a list you already have.")}{/if}
    </Empty>
  {:else if page.data}
    <DataTable label={t("Customers")} rows={page.data.customers} {columns} key={(c) => c.id} name={(c) => c.name} href={(c) => link(`customers/${c.id}`)} />
    <Pager {total} size={PAGE} bind:skip={() => offset, (skip) => setQuery({ from: skip ? String(skip) : "" })} />
  {/if}
</div>
{#if adding}<CustomerDialog onclose={() => { adding = false; }} />{/if}

<style>
  .find {
    flex: 1 1 14rem;
    max-width: 24rem;
  }
</style>
