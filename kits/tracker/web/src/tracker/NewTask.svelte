<!-- @component Makes a task. The project is the one that is looked at, and "Create another" keeps the dialog open. -->
<script lang="ts">
  import Checkbox from "../tegel/ui/Checkbox.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import Dialog from "../tegel/ui/Dialog.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Action } from "../tegel/ui/load.svelte";
  import NumberInput from "../tegel/ui/NumberInput.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { query, t } from "../workspace";
  import { api } from "./api";
  import { catalog } from "./catalog.svelte";
  import { findPeople, findTasks, type Choice as Pick } from "./choices";
  import Face from "./Face.svelte";
  import MarkdownInput from "./MarkdownInput.svelte";
  import NoProjects from "./NoProjects.svelte";
  import { openTask } from "./nav";
  import Picker from "./Picker.svelte";

  let { onclose }: { onclose: () => void } = $props();

  let title = $state("");
  let description = $state("");
  // The first ones, until others are chosen.
  let project = $derived((catalog.project(query().get("project") ?? "") ?? catalog.projects[0])?.id ?? "");
  let type = $derived((catalog.type("task") ?? catalog.types[0])?.id ?? "");
  let status = $derived(catalog.statuses.find((s) => s.category === "todo")?.id ?? "");
  let parent = $state.raw<Pick>();
  let assignee = $state("");
  let estimate = $state<number>();
  let size = $state("");
  let labels = $state("");
  let another = $state(false);
  let titleBox = $state<HTMLInputElement>();
  const creating = new Action();
  const scheme = $derived(catalog.project(project)?.estimates ?? "points");
  const above = $derived(catalog.types.filter((x) => x.level <= (catalog.type(type)?.level ?? 9) && x.level < 4).map((x) => x.id));

  async function create() {
    let key = "";
    const made = await creating.run(async () => {
      if (!title.trim()) throw new Error(t("A task needs a title."));
      const task = await api.create({
        projectId: project,
        typeId: type,
        parentId: parent?.id || undefined,
        title: title.trim(),
        description: description || undefined,
        statusId: status || undefined,
        assigneeId: assignee || undefined,
        estimate: scheme === "points" ? estimate : undefined,
        size: (scheme === "sizes" && size) || undefined,
      });
      const names = labels.split(/[\s,]+/).filter(Boolean);
      if (names.length) await api.setLabels(task.id, names);
      ({ key } = task);
    });
    if (!made) return;
    if (another) {
      toast.ok(t("Created {key}", { key }));
      title = "";
      description = "";
      titleBox?.focus();
    } else {
      onclose();
      openTask(key);
    }
  }
</script>

<Dialog open size="lg" title={t("New task")} {onclose} form={() => void create()}>
  {#if catalog.known && !catalog.projects.length}<NoProjects />
  {:else}
    <Choice label={t("Type")} bind:value={type} options={catalog.types.map((x) => ({ value: x.id, label: x.name }))} />
    <Field label={t("Title")}><Input bind:element={titleBox} bind:value={title} maxlength={500} autocomplete="off" autofocus /></Field>
    <MarkdownInput bind:value={description} rows={5} label={t("Description (markdown; @ mentions someone)")} onsend={() => void create()} />
    <div class="ui-fields">
      <Field label={t("Project")}><Select bind:value={project} options={catalog.projects.map((p) => ({ value: p.id, label: `${p.key} · ${p.name}` }))} /></Field>
      <Field label={t("Status")}><Select bind:value={status} options={catalog.statuses.map((s) => ({ value: s.id, label: s.name }))} /></Field>
      <div class="ui-field">
        <span class="ui-field-label" aria-hidden="true">{t("Parent")}</span>
        <Picker label={t("Parent")} value={parent?.id} search={(text) => findTasks(text, above, t("No parent"))} align="start" onpick={(choice) => { parent = choice.id ? choice : undefined; }}>
          {#snippet button()}<span class="picked">{parent ? `${parent.hint} ${parent.label}` : t("None")}</span>{/snippet}
        </Picker>
      </div>
      <div class="ui-field">
        <span class="ui-field-label" aria-hidden="true">{t("Assignee")}</span>
        <Picker label={t("Assignee")} value={assignee} search={findPeople} align="start" onpick={(choice) => { assignee = choice.id; }}>{#snippet button()}<Face id={assignee} named />{/snippet}</Picker>
      </div>
      {#if scheme === "points"}<Field label={t("Estimate")} optional><NumberInput min={0} bind:value={estimate} /></Field>
      {:else if scheme === "sizes"}<Field label={t("Size")} optional><Select bind:value={size} options={[{ value: "", label: t("None") }, ...catalog.sizes.map((s) => ({ value: s.id, label: s.id }))]} /></Field>{/if}
      <Field label={t("Labels")} optional help={t("Separated by spaces")}><Input bind:value={labels} autocomplete="off" /></Field>
    </div>
  {/if}
  <Failure text={creating.error} />
  {#snippet foot(close)}
    <div class="ui-dialog-extra"><Checkbox bind:checked={another}>{t("Create another")}</Checkbox></div>
    <Button onclick={close}>{t("Cancel")}</Button>
    <Button type="submit" variant="primary" busy={creating.busy} disabled={!catalog.projects.length}>{t("Create task")}</Button>
  {/snippet}
</Dialog>

<style>
  .ui-field > :global(.ui-button) {
    justify-content: start;
    font-weight: 400;
  }
  .picked {
    overflow-wrap: anywhere;
    text-align: start;
  }
</style>
