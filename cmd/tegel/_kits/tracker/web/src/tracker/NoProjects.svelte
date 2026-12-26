<!-- @component The first screen of a new company, or of somebody in no project. -->
<script lang="ts">
  import Folder from "@lucide/svelte/icons/folder";
  import Button from "../tegel/ui/Button.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import { link, t, workspace } from "../workspace";

  const may = $derived(workspace.can("tracker.project.create"));
</script>

{#snippet create()}<Button variant="primary" href={link("settings/projects")}><Icon name="plus" />{t("New project")}</Button>{/snippet}

<Empty icon={Folder} title={t("No projects yet")} actions={may ? create : undefined}>
  {t("A project holds tasks under one key, like BE-42.")} {may ? t("Create the first one.") : t("Ask somebody in charge to create one.")}
</Empty>
