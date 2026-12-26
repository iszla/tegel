<!-- @component Adds a task from one line: its project, type and title. -->
<script lang="ts">
  import Failure from "../tegel/ui/Failure.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Action } from "../tegel/ui/load.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import { t } from "../workspace";
  import { api } from "./api";
  import { catalog } from "./catalog.svelte";

  let { project, onadded }: { project?: string; onadded: () => Promise<unknown> } = $props();

  let chosen = $derived(project ?? catalog.projects[0]?.id ?? "");
  let type = $derived((catalog.type("task") ?? catalog.types[0])?.id ?? "");
  let title = $state("");
  const adding = new Action();

  async function add(event: SubmitEvent) {
    event.preventDefault();
    if (!title.trim()) return;
    if (!(await adding.run(() => api.create({ projectId: chosen, typeId: type, title: title.trim() })))) return;
    title = "";
    await onadded();
  }
</script>

<form class="ui-row" onsubmit={add}>
  <span class="short"><Select aria-label={t("New task's project")} bind:value={chosen} options={catalog.projects.map((p) => ({ value: p.id, label: p.key }))} /></span>
  <span class="short"><Select aria-label={t("New task's type")} bind:value={type} options={catalog.types.map((x) => ({ value: x.id, label: x.name }))} /></span>
  <span class="title"><Input aria-label={t("New task's title")} placeholder={t("New task: type a title and press Enter")} autocomplete="off" maxlength={500} bind:value={title} /></span>
</form>
<Failure text={adding.error} />

<style>
  .short {
    flex: 0 1 8rem;
  }
  .title {
    flex: 1 1 14rem;
  }
</style>
