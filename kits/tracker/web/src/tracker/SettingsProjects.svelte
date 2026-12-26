<!-- @component The settings section with every project. -->
<script lang="ts">
  import Lock from "@lucide/svelte/icons/lock";
  import Button from "../tegel/ui/Button.svelte";
  import Checkbox from "../tegel/ui/Checkbox.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { go, link, msg, t, workspace } from "../workspace";
  import { api } from "./api";
  import { catalog } from "./catalog.svelte";
  import { settingsPath } from "./nav";
  import { schemes } from "./words";

  const load = new Load(() => api.projects(true));
  let form = $state<{ name: string; key: string; private: boolean }>();

  async function create() {
    const { name, key, private: hidden } = $state.snapshot(form!);
    await api.createProject(key.toUpperCase(), name.trim(), hidden);
    await catalog.reload();
    // With a first project, the tracker's pages open up.
    if (!workspace.can("tracker.task.view")) await workspace.reload();
    go(settingsPath(key.toUpperCase()));
  }
</script>

<Section title={t("Projects")} sub={t("Every task belongs to a project, whose key starts the task's, as in BE-42. Open a project to change its estimates, fields, access and logged time.")}>
  {#snippet actions()}<Button variant="primary" onclick={() => { form = { name: "", key: "", private: false }; }}><Icon name="plus" />{t("New project")}</Button>{/snippet}
  <Failure text={load.error} />
  {#if load.data?.length}
    <Table label={t("Projects")}>
      <thead><tr><th>{t("Key")}</th><th>{t("Project")}</th><th>{t("Estimates")}</th></tr></thead>
      <tbody>
        {#each load.data as p (p.id)}
          {const scheme = $derived(schemes.find((s) => s.id === p.estimates))}
          <tr>
            <td class="ui-tight ui-muted">{p.key}</td>
            <td>
              <span class="ui-row">
                <a class="ui-table-link" href={link(settingsPath(p.key))}>{p.name}</a>
                {#if p.private}<span class="ui-row ui-muted"><Lock class="ui-icon" aria-hidden="true" />{t("Private")}</span>{/if}
                {#if p.archived}<Tag text={t(msg("Archived", "project"))} />{/if}
              </span>
            </td>
            <td class="ui-muted">{scheme && t(scheme.name)}</td>
          </tr>
        {/each}
      </tbody>
    </Table>
  {:else if load.data}<p class="ui-muted">{t("No projects yet.")}</p>{/if}
</Section>
{#if form}
  <FormDialog open size="sm" title={t("New project")} action={t("Create project")} onsave={create} onclose={() => { form = undefined; }}>
    <Field label={t("Name")}><Input bind:value={form.name} required maxlength={100} autofocus autocomplete="off" /></Field>
    <Field label={t("Key")} help={t("2 to 10 letters and digits")}><Input bind:value={form.key} required pattern="[A-Za-z][A-Za-z0-9]&#123;1,9&#125;" autocomplete="off" autocapitalize="characters" /></Field>
    <Checkbox bind:checked={form.private} help={t("Only people you add see it")}>{t("Private project")}</Checkbox>
  </FormDialog>
{/if}
