<!-- @component Installs an app: what it may do, where, and what it is told. -->
<script lang="ts">
  import CheckboxGroup from "../tegel/ui/CheckboxGroup.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import { t } from "../workspace";
  import { api, type InstalledApp } from "./api";
  import { catalog } from "./catalog.svelte";
  import { roleOptions } from "./words";

  let { onclose, oninstalled }: { onclose: () => void; oninstalled: (got: InstalledApp) => Promise<unknown> } = $props();

  const events = new Load(() => api.appEvents());
  const form = $state({ name: "", id: "", description: "", role: "tracker-viewer", projects: [] as string[], url: "", events: [] as string[] });

  async function install() {
    const app = $state.snapshot(form);
    const url = app.url.trim();
    await oninstalled(
      await api.installApp({
        id: app.id.trim(),
        name: app.name.trim(),
        description: app.description.trim() || undefined,
        role: app.role,
        projects: app.projects.length ? app.projects : undefined,
        webhookUrl: url || undefined,
        events: url ? app.events : undefined,
      }),
    );
  }
</script>

<FormDialog open size="lg" title={t("Install an app")} action={t("Install")} onsave={install} {onclose}>
  <div class="ui-fields">
    <Field label={t("Name")}><Input bind:value={form.name} placeholder="GitHub" required autofocus autocomplete="off" /></Field>
    <Field label={t("Id")} help={t("Lowercase letters, digits and hyphens")}><Input bind:value={form.id} placeholder="github" required pattern="[a-z][a-z0-9\-]&#123;1,31&#125;" autocomplete="off" /></Field>
  </div>
  <Field label={t("Description")} optional><Input bind:value={form.description} placeholder={t("Links pull requests to tasks")} autocomplete="off" /></Field>
  <Field label={t("Role")} help={t("What it may do")}><Select bind:value={form.role} options={roleOptions()} /></Field>
  <CheckboxGroup row label={t("Projects")} bind:value={form.projects} options={catalog.projects.map((p) => ({ value: p.id, label: p.name }))} />
  <p class="ui-muted">{t("None picked: every project, private ones too")}</p>
  <Field label={t("Webhook URL")} help={t("Can be left empty. Signed with the app's secret")}><Input type="url" bind:value={form.url} placeholder="https://example.com/hooks/tracker" autocomplete="off" /></Field>
  {#if form.url.trim()}<CheckboxGroup row label={t("Events")} bind:value={form.events} options={(events.data ?? []).map((value) => ({ value, label: value }))} />{/if}
</FormDialog>
