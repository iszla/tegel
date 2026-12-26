<!-- @component The settings section for the steps of a deal. -->
<script lang="ts">
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Button from "../tegel/ui/Button.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import NumberInput from "../tegel/ui/NumberInput.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import SortableList from "../tegel/ui/SortableList.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { t } from "../workspace";
  import { api } from "./api";

  type Row = { key: string; id: string; name: string; probability?: number };
  const load = new Load(api.setup);
  let rows = $state<Row[]>([]);
  $effect(() => {
    rows = (load.data?.stages ?? []).map((s) => ({ ...s, key: s.id }));
  });
  const saving = new Action();
  let added = 0;

  async function save(event: SubmitEvent) {
    event.preventDefault();
    const done = await saving.run(async () => {
      await api.setStages(rows.map(({ id, name, probability }) => ({ id, name, probability: probability ?? 0 })));
      await load.reload();
    });
    if (done) toast.ok(t("Saved"));
  }
</script>

<Section title={t("Deal stages")} sub={t("The columns of the board. The probability is used for expected income. A stage with open deals can't be removed.")}>
  {#if rows.length}
    <form class="ui-stack" onsubmit={save}>
      <SortableList items={rows} key={(s) => s.key} name={(s) => s.name || t("New stage")} onreorder={(next) => { rows = next; }}>
        {#snippet children(s)}
          <div class="row">
            <div class="name"><Input aria-label={t("Name")} bind:value={s.name} maxlength={40} required autocomplete="off" /></div>
            <div class="percent"><NumberInput aria-label={t("Probability, percent")} bind:value={s.probability} min={0} max={100} decimals={0} after="%" required /></div>
            <Button variant="ghost" square aria-label={t("Remove {name}", { name: s.name })} disabled={rows.length === 1} onclick={() => { rows = rows.filter((other) => other.key !== s.key); }}><Trash2 class="ui-icon" /></Button>
          </div>
        {/snippet}
      </SortableList>
      <Failure text={saving.error} />
      <div class="ui-row">
        <Button type="submit" variant="primary" busy={saving.busy}>{t("Save")}</Button>
        <Button disabled={rows.length >= 12} onclick={() => { rows.push({ key: `new-${added++}`, id: "", name: "", probability: 50 }); }}><Icon name="plus" />{t("Add a stage")}</Button>
      </div>
    </form>
  {/if}
  <Failure text={load.error} />
</Section>

<style>
  .row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }
  .name {
    flex: 1;
    min-width: 0;
  }
  .percent {
    flex: none;
    width: 6rem;
  }
</style>
