<!-- @component Adds customers from a CSV file: choose it, say where each column goes, see what will happen, import. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Checkbox from "../tegel/ui/Checkbox.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import FileDrop from "../tegel/ui/FileDrop.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import { link, msg, t, title } from "../workspace";
  import { api, type Columns, type Imported } from "./api";

  const MAX_BYTES = 3_500_000; // the server takes 4 MiB, as JSON

  title(() => t("Import customers"));
  const fields = new Load(api.fields);
  const work = new Action();
  let file = $state.raw<{ name: string; text: string }>();
  let columns = $state.raw<Columns>();
  let to = $state<string[]>([]);
  let duplicates = $state(false);
  let trial = $state.raw<Imported>();
  let done = $state.raw<Imported>();

  const step = $derived(done ? 3 : trial ? 2 : columns ? 1 : 0);
  const steps = $derived([t("Choose file"), t("Match columns"), t("Check")]);
  const places = $derived<Record<string, string>>({
    name: t("Name"),
    kind: t("Type"),
    number: t("Company number"),
    vat_number: t("VAT number"),
    email: t("Email"),
    phone: t("Phone"),
    website: t("Website"),
    address: t("Address"),
    postcode: t("Postcode"),
    city: t("City"),
    country: t("Country"),
    tags: t("Tags"),
    contact_name: t("Contact person"),
    contact_title: t("Contact person's title"),
    contact_email: t("Contact person's email"),
    contact_phone: t("Contact person's phone"),
  });
  const targets = $derived([
    { value: "", label: t("Skip") },
    ...(columns?.places ?? []).map((p) => ({ value: p, label: places[p] ?? p })),
    ...(fields.data ?? []).map((f) => ({ value: `field:${f.id}`, label: f.name })),
  ]);
  const hidden = $derived(trial ? trial.problems + trial.duplicates - trial.rows.length : 0);

  /** Reads UTF-8, or what Excel in Swedish saves CSV as. */
  function decode(bytes: ArrayBuffer): string {
    try {
      return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    } catch {
      return new TextDecoder("windows-1252").decode(bytes);
    }
  }
  const read = ([chosen]: File[]) =>
    work.run(async () => {
      if (chosen.size > MAX_BYTES) throw new Error(t("The file is too large. Split it and import the parts."));
      const text = decode(await chosen.arrayBuffer());
      const found = await api.columns(text);
      file = { name: chosen.name, text };
      columns = found;
      to = found.columns.map((c) => c.to);
    });
  const attempt = (both: boolean) =>
    work.run(async () => {
      trial = await api.import({ file: file!.text, to: $state.snapshot(to), duplicates: both, try: true });
      duplicates = both;
    });
  const run = () =>
    work.run(async () => {
      done = await api.import({ file: file!.text, to: $state.snapshot(to), duplicates, try: false });
    });
  function back() {
    work.error = undefined;
    if (step === 2) trial = undefined;
    else columns = undefined;
  }
  /** A place takes one column, so the one that had it lets go. */
  const place = (i: number, where = "") => { to = to.map((old, j) => (j === i ? where : old === where ? "" : old)); };
</script>

<div class="ui-stack page">
  <PageHead title={t("Import customers")} sub={file && columns ? t("{name} · {rows, plural, one {# row} other {# rows}}", { name: file.name, rows: columns.rows }) : undefined} back={{ href: link("customers"), label: t("Customers") }} />
  <ol>
    {#each steps as name, i (name)}
      <li class={{ on: i === step }} aria-current={i === step ? "step" : undefined}><span>{#if i < step}<Icon name="check" />{:else}{i + 1}{/if}</span>{name}</li>
    {/each}
  </ol>
  {#if done}
    <p>{t("{added, plural, one {# customer was added.} other {# customers were added.}}", { added: done.added })}</p>
    <div><Button variant="primary" href={link("customers")}>{t("Show customers")}</Button></div>
  {:else if trial}
    <p>
      {t("{added, plural, one {# customer will be added.} other {# customers will be added.}}", { added: trial.added })}
      {#if trial.problems}{t("{problems, plural, one {# row has a problem and is left out.} other {# rows have problems and are left out.}}", { problems: trial.problems })}{/if}
    </p>
    {#if trial.duplicates}
      <Checkbox bind:checked={() => duplicates, (both) => void attempt(both)}>
        {t("{rows, plural, one {Also add # row that looks like a customer you already have} other {Also add # rows that look like customers you already have}}", { rows: trial.duplicates })}
      </Checkbox>
    {/if}
    {#if trial.rows.length}
      <Table label={t("Import customers")}>
        <thead><tr><th scope="col" class="ui-end">{t("Row")}</th><th scope="col">{t("Name")}</th><th scope="col">{t(msg("What", "about a row"))}</th></tr></thead>
        <tbody>
          {#each trial.rows as r (r.row)}
            <tr><td class="ui-end">{r.row}</td><td>{r.name}</td><td class={r.problem ? "bad" : "ui-muted"}>{r.problem || t("Looks like {same}", { same: r.same })}</td></tr>
          {/each}
        </tbody>
      </Table>
    {/if}
    {#if hidden > 0}<p class="ui-muted">{t("{hidden, plural, one {and # more} other {and # more}}", { hidden })}</p>{/if}
  {:else if columns}
    <Table label={t("Match columns")} blocks>
      <thead><tr><th scope="col">{t("Your column")}</th><th scope="col">{t("Example")}</th><th scope="col">{t("Goes to")}</th></tr></thead>
      <tbody>
        {#each columns.columns as c, i (i)}
          <tr>
            <th scope="row">{c.name}</th>
            <td class="ui-muted" data-label={t("Example")}>{c.example}</td>
            <td data-label={t("Goes to")}><Select aria-label={t("Where {name} goes", { name: c.name })} bind:value={() => to[i], (where) => place(i, where)} options={targets} /></td>
          </tr>
        {/each}
      </tbody>
    </Table>
  {:else}
    <FileDrop
      label={t("Choose a CSV file, or drop it here")}
      help={t("Excel and other spreadsheet programs can save as CSV. The first row must name the columns.")}
      accept=".csv,.txt,text/csv"
      busy={work.busy}
      onfiles={(files) => void read(files)}
    />
  {/if}
  <Failure text={work.error} />
  {#if step === 1 || step === 2}
    <div class="ui-row">
      <Button onclick={back}>{t("Back")}</Button>
      {#if trial}<Button variant="primary" busy={work.busy} disabled={!trial.added} onclick={() => void run()}>{t("{added, plural, one {Import # customer} other {Import # customers}}", { added: trial.added })}</Button>
      {:else}<Button variant="primary" busy={work.busy} onclick={() => void attempt(false)}>{t("Next")}</Button>{/if}
    </div>
  {/if}
</div>

<style>
  .page {
    max-width: 46rem;
  }
  ol {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem 1.5rem;
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    color: var(--muted);
    font-weight: 500;
  }
  li > span {
    display: grid;
    place-items: center;
    width: 1.5rem;
    height: 1.5rem;
    border-radius: 50%;
    background: var(--surface-2);
    font-size: 0.8rem;
  }
  .on {
    color: var(--ink);
  }
  .on > span {
    background: var(--accent);
    color: var(--accent-ink);
  }
  .bad {
    color: var(--bad);
  }
</style>
