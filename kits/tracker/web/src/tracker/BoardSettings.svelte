<!-- @component Changes a board: its name, which projects it shows, its columns of statuses, and its rows. The server asks for a lead of its project. -->
<script lang="ts">
  import { untrack } from "svelte";
  import Button from "../tegel/ui/Button.svelte";
  import CheckboxGroup from "../tegel/ui/CheckboxGroup.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import NumberInput from "../tegel/ui/NumberInput.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import SortableList from "../tegel/ui/SortableList.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { go, link, t } from "../workspace";
  import { api, leaf, type Board, type Category } from "./api";
  import { attempt } from "./attempt";
  import { catalog } from "./catalog.svelte";

  let { board, onclose, onsaved }: { board: Board; onclose: () => void; onsaved: () => Promise<unknown> } = $props();

  type Column = { key: number; name: string; statuses: string[] };
  let added = 0;
  const form = $state(
    untrack(() => ({
      name: board.name,
      rows: board.groupBy ?? "",
      days: board.doneDays as number | undefined,
      projects: board.filter.values ?? [],
      columns: (board.columns ?? []).map((c): Column => ({ key: added++, name: c.name, statuses: c.statuses ?? [] })),
    })),
  );
  // A filter made through the API isn't shown here, and is kept.
  const simple = $derived(board.filter.field === "project" && !board.filter.children?.length);
  const nameOf = (id: string) => catalog.status(id)?.name ?? id;
  const columnOf = (id: string) => form.columns.find((c) => c.statuses.includes(id));
  const left = $derived(catalog.statuses.filter((s) => !columnOf(s.id)));

  // A status is in one column: putting it in another takes it from there. A
  // column without a name gets that of its first status.
  function put(column: Column, id: string) {
    for (const c of form.columns) c.statuses = c.statuses.filter((s) => s !== id);
    column.statuses.push(id);
    if (!column.name.trim()) column.name = nameOf(id);
  }
  /** Gives a status a column of its own, before those for later kinds of work. */
  function addFor(id: string) {
    const order: Category[] = ["todo", "in_progress", "blocked", "done"];
    const rank = (s: string) => order.indexOf(catalog.status(s)?.category ?? "todo");
    const at = form.columns.findIndex((c) => c.statuses.length && c.statuses.every((s) => rank(s) > rank(id)));
    form.columns.splice(at < 0 ? form.columns.length : at, 0, { key: added++, name: nameOf(id), statuses: [id] });
  }

  async function save() {
    const empty = form.columns.find((c) => !c.statuses.length);
    if (empty) throw new Error(t("“{name}” has no status. Give it one, or remove the column.", { name: empty.name }));
    await api.updateBoard({
      ...board,
      name: form.name.trim(),
      groupBy: form.rows,
      doneDays: form.days ?? 0,
      filter: simple ? leaf("project", ...form.projects) : board.filter,
      columns: form.columns.map((c) => ({ name: c.name.trim(), statuses: c.statuses })),
    });
    await onsaved();
  }
  async function remove() {
    if (!(await confirm({ title: t("Delete {name}?", { name: board.name }), text: t("It is deleted for everyone. The tasks stay."), action: t("Delete"), danger: true }))) return;
    if (await attempt(() => api.deleteBoard(board.id))) go("tracker/boards");
  }
</script>

{#snippet extra()}<Button variant="ghost" onclick={() => void remove()}>{t("Delete board")}</Button>{/snippet}

<FormDialog open size="lg" title={t("Board settings")} action={t("Save board")} onsave={save} {onclose} {extra}>
  <Field label={t("Name")}><Input bind:value={form.name} required maxlength={100} autocomplete="off" /></Field>
  {#if simple}<CheckboxGroup row label={t("Projects")} bind:value={form.projects} options={catalog.projects.map((p) => ({ value: p.id, label: p.name }))} />
  {:else}<p class="ui-muted">{t("This board has a custom filter, set through the API.")}</p>{/if}
  <section class="ui-stack">
    <div>
      <h3>{t("Columns")}</h3>
      <p class="ui-muted">{t("Each column shows the tasks with its statuses. The topmost is furthest to the left; drag to change the order.")}</p>
    </div>
    <SortableList items={form.columns} key={(c) => c.key} name={(c) => c.name || t("New column")} onreorder={(next) => { form.columns = next; }}>
      {#snippet children(c)}
        <div class="column">
          <div class="head">
            <Input aria-label={t("Column name")} placeholder={t("Column name")} bind:value={c.name} required maxlength={60} autocomplete="off" />
            <Button variant="ghost" square aria-label={t("Remove column {name}", { name: c.name })} onclick={() => { form.columns = form.columns.filter((other) => other.key !== c.key); }}><Icon name="x" /></Button>
          </div>
          <div class="ui-row">
            {#each c.statuses as id (id)}<Tag text={nameOf(id)} onremove={() => { c.statuses = c.statuses.filter((s) => s !== id); }} />{/each}
            <span class="add">
              <Select
                aria-label={t("Status for the column")}
                bind:value={() => "", (id) => { if (id) put(c, id); }}
                options={[
                  { value: "", label: c.statuses.length ? t("Add a status") : t("Choose a status") },
                  ...catalog.statuses.filter((s) => !c.statuses.includes(s.id)).map((s) => {
                    const other = columnOf(s.id)?.name;
                    return { value: s.id, label: other ? t("{name} (moves from {other})", { name: s.name, other }) : s.name };
                  }),
                ]}
              />
            </span>
          </div>
        </div>
      {/snippet}
    </SortableList>
    <div class="ui-row">
      <Button onclick={() => { form.columns.push({ key: added++, name: "", statuses: [] }); }}><Icon name="plus" />{t("Add column")}</Button>
      {#if catalog.admin}<a class="ui-link" href={link("settings/statuses")} target="_blank">{t("Manage statuses")}</a>{/if}
    </div>
    {#if left.length}
      <div class="ui-row">
        <span class="ui-muted">{t("In no column. Tasks with these are shown last, in a column of their own:")}</span>
        {#each left as s (s.id)}<Button small aria-label={t("Add a column for {name}", { name: s.name })} onclick={() => addFor(s.id)}><Icon name="plus" />{s.name}</Button>{/each}
      </div>
    {/if}
  </section>
  <div class="ui-fields">
    <Field label={t("Rows")}><Select bind:value={form.rows} options={[{ value: "", label: t("No grouping") }, { value: "assignee", label: t("By assignee") }, { value: "parent", label: t("By parent") }, { value: "type", label: t("By type") }]} /></Field>
    <Field label={t("Hide done tasks after")} help={t("days (0: never)")}><NumberInput bind:value={form.days} min={0} decimals={0} /></Field>
  </div>
</FormDialog>

<style>
  h3 {
    font-size: 1rem;
  }
  .column {
    display: grid;
    gap: 0.4rem;
  }
  .head {
    display: flex;
    gap: 0.4rem;
  }
  .add {
    flex: 0 1 12rem;
  }
</style>
