<!-- @component A project's name and key, how its tasks are estimated, and whether time is logged. -->
<script lang="ts">
  import { untrack } from "svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Action } from "../tegel/ui/load.svelte";
  import Radio from "../tegel/ui/Radio.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Switch from "../tegel/ui/Switch.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { go, t } from "../workspace";
  import { api, type Project } from "./api";
  import { attempt } from "./attempt";
  import { catalog } from "./catalog.svelte";
  import { settingsPath } from "./nav";
  import { schemes } from "./words";

  let { project }: { project: Project } = $props();

  let name = $state(untrack(() => project.name));
  let key = $state(untrack(() => project.key));
  const saving = new Action();
  const change = (what: () => Promise<unknown>) =>
    attempt(async () => {
      await what();
      await catalog.reload();
    });

  async function save(event: SubmitEvent) {
    event.preventDefault();
    const next = key.toUpperCase();
    const saved = await saving.run(async () => {
      if (name.trim() !== project.name) await api.renameProject(project.id, name.trim());
      if (next === project.key) return catalog.reload();
      await api.renameProjectKey(project.id, next);
      await catalog.reload();
      go(settingsPath(next), { replace: true });
    });
    if (saved) toast.ok(t("Saved"));
  }
</script>

<Section title={t("General")} sub={t("The key starts the key of every task. If you change it, the old keys still lead to the tasks.")}>
  <form class="ui-stack" onsubmit={save}>
    <div class="ui-fields">
      <Field label={t("Name")}><Input bind:value={name} maxlength={100} required autocomplete="off" /></Field>
      <Field label={t("Key")} help={t("2 to 10 letters and digits")}><Input bind:value={key} pattern="[A-Za-z][A-Za-z0-9]&#123;1,9&#125;" required autocomplete="off" /></Field>
    </div>
    <Failure text={saving.error} />
    <div><Button type="submit" variant="primary" busy={saving.busy} disabled={name.trim() === project.name && key.toUpperCase() === project.key}>{t("Save")}</Button></div>
  </form>
</Section>
<Section title={t("Estimates")} sub={t("How tasks here are estimated. A task that moves to a project with another way loses its estimate.")}>
  <Radio label={t("Estimates")} bind:value={() => project.estimates, (next) => void change(() => api.setEstimates(project.id, next))} options={schemes.map((s) => ({ value: s.id, label: t(s.name), help: t(s.text) }))} />
</Section>
<Section title={t("Logged time")} sub={t("Time per person, epic and day. Everyone logs their own in My week, and those who lead the project see all of it in the reports.")}>
  <Switch checked={project.worklogs} onchange={(on) => void change(() => api.setWorklogs(project.id, on))}>{t("Log time in {name}", { name: project.name })}</Switch>
</Section>
<Section title={t("Archive")} sub={t("Hides the project and its tasks from lists")}>
  <div><Button onclick={() => void change(() => api.archiveProject(project.id, !project.archived))}>{project.archived ? t("Restore project") : t("Archive project")}</Button></div>
</Section>
