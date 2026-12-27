<!-- @component The settings section for the periods that work is planned for. -->
<script lang="ts">
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Button from "../tegel/ui/Button.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import { format, t } from "../workspace";
  import AddPeriod from "./AddPeriod.svelte";
  import { api } from "./api";
  import { attempt } from "./attempt";
  import InPlace from "./InPlace.svelte";
  import { periods } from "./lists.svelte";

  const load = new Load(() => api.periods());
  const list = $derived(load.data ?? []);
  let adding = $state(false);
  const change = (what: () => Promise<unknown>) =>
    attempt(async () => {
      await what();
      await Promise.all([periods.reload(), load.reload()]);
    });
</script>

<Section title={t("Planning periods")} sub={t("Periods follow each other without gaps, and a new one comes after the last. Only the first or the last can be deleted, when nothing is planned for it.")}>
  {#snippet actions()}<Button variant="primary" onclick={() => { adding = true; }}><Icon name="plus" />{t("Add a period")}</Button>{/snippet}
  <Failure text={load.error} />
  {#if list.length}
    <Table label={t("Planning periods")}>
      <thead><tr><th>{t("Name")}</th><th>{t("From")}</th><th>{t("To")}</th><th><span class="ui-hidden">{t("Delete")}</span></th></tr></thead>
      <tbody>
        {#each list as p, i (p.id)}
          <tr>
            <td><InPlace label={t("Name of {name}", { name: p.name })} value={p.name} required onsave={(name) => change(() => api.renamePeriod(p.id, name))} /></td>
            <td>{format.date(p.start)}</td>
            <td>{format.date(p.end)}</td>
            <td class="ui-tight">{#if i === 0 || i === list.length - 1}<Button square variant="ghost" aria-label={t("Delete {name}", { name: p.name })} onclick={() => void change(() => api.deletePeriod(p.id))}><Trash2 class="ui-icon" /></Button>{/if}</td>
          </tr>
        {/each}
      </tbody>
    </Table>
  {/if}
</Section>
{#if adding}<AddPeriod last={list.at(-1)} onclose={() => { adding = false; }} onadded={load.reload} />{/if}
