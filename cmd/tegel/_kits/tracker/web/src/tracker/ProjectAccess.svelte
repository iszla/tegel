<!-- @component Who has which role in a project. "Everyone" makes it public, and without them it is private. -->
<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import { msg, t } from "../workspace";
  import { api, type Project } from "./api";
  import { attempt } from "./attempt";
  import { findSomebody } from "./choices";
  import { subjectName } from "./names.svelte";
  import Picker from "./Picker.svelte";
  import { roleOptions, roles } from "./words";

  let { project }: { project: Project } = $props();

  const load = new Load(() => api.access(project.id));
  let role = $state("tracker-member");
  const set = (subject: string, role: string) =>
    void attempt(async () => {
      await api.setRole(project.id, subject, role);
      await load.reload();
    });
  const options = (own: string) => [...roleOptions(), ...(roles.some((r) => r.id === own) ? [] : [{ value: own, label: own }])];
</script>

{#snippet add()}<Icon name="plus" />{t("Add someone")}{/snippet}

<Section title={t("Access")} sub={t("Who can see the tasks, work with them, or lead the project and change these settings. Everyone in the company can work in a public project.")}>
  <Failure text={load.error} />
  {#if load.data}
    <Table label={t("Access")}>
      <thead><tr><th>{t(msg("Who", "has access"))}</th><th>{t("Role")}</th><th><span class="ui-hidden">{t("Remove")}</span></th></tr></thead>
      <tbody>
        {#each load.data as a (a.subject + a.role)}
          {const who = $derived(subjectName(a.subject))}
          <tr>
            <td>{who}</td>
            <td><Select aria-label={t("Role of {who}", { who })} bind:value={() => a.role, (next) => set(a.subject, next)} options={options(a.role)} /></td>
            <td class="ui-tight"><Button square variant="ghost" aria-label={t("Remove {name}", { name: who })} onclick={() => set(a.subject, "")}><Icon name="x" /></Button></td>
          </tr>
        {/each}
      </tbody>
    </Table>
    <div class="ui-row">
      <span><Select aria-label={t("Role to give")} bind:value={role} options={roleOptions()} /></span>
      <Picker label={t("Pick a person")} button={add} search={findSomebody} align="start" onpick={(who) => set(`user:${who.id}`, role)} />
      {#if !load.data.some((a) => a.subject === "group:everyone")}<Button onclick={() => set("group:everyone", "tracker-member")}>{t("Make public")}</Button>{/if}
    </div>
  {/if}
</Section>
