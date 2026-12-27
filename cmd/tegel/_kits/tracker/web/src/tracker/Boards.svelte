<!-- @component The boards of the projects the reader can see. -->
<script lang="ts">
  import Columns3 from "@lucide/svelte/icons/columns-3";
  import Button from "../tegel/ui/Button.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import Table from "../tegel/ui/Table.svelte";
  import { go, msg, t, title } from "../workspace";
  import { api, leaf } from "./api";
  import { catalog } from "./catalog.svelte";
  import Keys from "./Keys.svelte";
  import { boardLink } from "./nav";
  import NoProjects from "./NoProjects.svelte";
  import ProjectMark from "./ProjectMark.svelte";

  title(() => t("Boards"));
  const load = new Load(() => api.boards());
  const rows = { "": msg("None"), assignee: msg("By assignee"), parent: msg("By parent"), type: msg("By type") };
  let adding = $state(false);
  let name = $state("");
  let project = $derived(catalog.projects[0]?.id ?? "");

  async function create() {
    const columns = catalog.statuses.map((s) => ({ name: s.name, statuses: [s.id] }));
    const board = await api.createBoard({ id: "", projectId: project, name: name.trim(), filter: leaf("project", project), columns });
    go(`tracker/boards/${board.id}`);
  }
</script>

{#snippet add()}<Button variant="primary" onclick={() => { name = ""; adding = true; }}><Icon name="plus" />{t("New board")}</Button>{/snippet}

<div class="ui-stack">
  <PageHead title={t("Boards")} sub={t("Tasks in columns by their status")}>{#if load.data?.length}{@render add()}{/if}</PageHead>
  <Failure text={load.error} onretry={load.reload} />
  {#if !catalog.projects.length}<NoProjects />
  {:else if load.data?.length === 0}<Empty icon={Columns3} title={t("No boards yet.")} actions={add} />
  {:else if load.data}
    <Table label={t("Boards")}>
      <thead><tr><th>{t("Board")}</th><th>{t("Project")}</th><th>{t("Columns")}</th><th>{t("Rows")}</th></tr></thead>
      <tbody>
        {#each load.data as board (board.id)}
          <tr>
            <td><a class="ui-table-link" href={boardLink(board.id)}>{board.name}</a></td>
            <td><span class="ui-row"><ProjectMark id={board.projectId} />{catalog.project(board.projectId)?.name}</span></td>
            <td class="ui-muted">{(board.columns ?? []).map((c) => c.name).join(" · ")}</td>
            <td class="ui-muted">{t(rows[board.groupBy ?? ""])}</td>
          </tr>
        {/each}
      </tbody>
    </Table>
  {/if}
</div>
<FormDialog bind:open={adding} size="sm" title={t("New board")} action={t("Create")} onsave={create}>
  <Field label={t("Board name")}><Input bind:value={name} required maxlength={100} autofocus autocomplete="off" /></Field>
  <Field label={t("Project")}><Select bind:value={project} options={catalog.projects.map((p) => ({ value: p.id, label: p.name }))} /></Field>
</FormDialog>
<Keys />
