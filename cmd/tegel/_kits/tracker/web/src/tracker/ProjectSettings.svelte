<!-- @component A project's own settings, for those who lead it. -->
<script lang="ts">
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import SubNav from "../tegel/ui/SubNav.svelte";
  import { link, msg, t, title, workspace } from "../workspace";
  import { api } from "./api";
  import { catalog } from "./catalog.svelte";
  import Keys from "./Keys.svelte";
  import { settingsPath } from "./nav";
  import ProjectAccess from "./ProjectAccess.svelte";
  import ProjectFields from "./ProjectFields.svelte";
  import ProjectGeneral from "./ProjectGeneral.svelte";

  let { key, section = "general" }: { key: string; section?: string } = $props();

  // The archived ones too, and again after a change of any.
  const load = new Load(() => api.projects((void catalog.projects, true)));
  const wanted = $derived(key.toUpperCase());
  const project = $derived((load.data ?? catalog.projects).find((p) => p.key === wanted));
  title(() => project?.name ?? wanted);
  const sections = { general: msg("General"), fields: msg("Fields"), members: msg("Access") };
  const at = $derived(section in sections ? section : "general");
</script>

<div class="ui-stack">
  <Failure text={load.error} />
  {#if project}
    <PageHead title={project.name} sub={[project.key, project.private && t("private"), project.archived && t("archived")].filter(Boolean).join(" · ")} back={workspace.can("tracker.project.create") ? { href: link("settings/projects"), label: t("Projects") } : undefined} />
    <SubNav label={t("Settings")} path={link(settingsPath(project.key, at))} groups={[{ items: Object.entries(sections).map(([id, name]) => ({ href: link(settingsPath(project.key, id)), label: t(name) })) }]}>
      {#key project.id}
        {#if at === "fields"}<ProjectFields {project} />
        {:else if at === "members"}<ProjectAccess {project} />
        {:else}<ProjectGeneral {project} />{/if}
      {/key}
    </SubNav>
  {:else if load.data}<Empty title={t("No project {key}.", { key: wanted })} />{/if}
</div>
<Keys />
