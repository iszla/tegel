<!-- @component Saves the list's filters under a name: for the reader, for the filtered project (by its leads), or for everyone. -->
<script lang="ts">
  import Bookmark from "@lucide/svelte/icons/bookmark";
  import Button from "../tegel/ui/Button.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import Radio from "../tegel/ui/Radio.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { t } from "../workspace";
  import { api, type SavedView } from "./api";
  import { catalog } from "./catalog.svelte";
  import { views } from "./lists.svelte";
  import { filters } from "./nav";

  let open = $state(false);
  let name = $state("");
  let scope = $state<SavedView["scope"]>("personal");
  const project = $derived(catalog.project(filters().get("project") ?? ""));

  async function save() {
    await api.saveView({ name: name.trim(), scope, projectId: scope === "project" ? project?.id : undefined, query: filters().toString() } as SavedView);
    await views.reload();
    toast.ok(t("Saved"));
  }
</script>

<Button onclick={() => { name = ""; scope = "personal"; open = true; }}><Bookmark class="ui-icon" />{t("Save view")}</Button>
<FormDialog bind:open size="sm" title={t("Save view")} onsave={save}>
  <Field label={t("Name of the view")}><Input bind:value={name} required maxlength={80} autofocus autocomplete="off" /></Field>
  <Radio
    label={t("Who sees it")}
    bind:value={scope}
    options={[
      { value: "personal" as const, label: t("Only me") },
      ...(project ? [{ value: "project" as const, label: t("Everyone in {name}", { name: project.name }) }] : []),
      ...(catalog.admin ? [{ value: "tenant" as const, label: t("Everyone") }] : []),
    ]}
  />
</FormDialog>
