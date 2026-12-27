<!-- @component What AI assistants a person has connected, each with a key of its own. -->
<script lang="ts">
  import Bot from "@lucide/svelte/icons/bot";
  import Button from "../tegel/ui/Button.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import CopyField from "../tegel/ui/CopyField.svelte";
  import Dialog from "../tegel/ui/Dialog.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import { api, type Assistant } from "./api";
  import { workspace } from "./current.svelte";
  import { format } from "./format";
  import { t } from "./language.svelte";

  const assistants = new Load(api.assistants);
  const change = new Action();
  const day = (at: string) => format.shortDate(new Date(at));
  const about = (a: Assistant) => [
    a.writes ? t("Looks and changes") : t("Only looks"),
    a.used ? t("used {day}", { day: day(a.used) }) : t("never used"),
    a.expires && (new Date(a.expires) < new Date() ? t("stopped working {day}", { day: day(a.expires) }) : t("works until {day}", { day: day(a.expires) })),
  ];
  async function remove(a: Assistant) {
    if (!(await confirm({ title: t("Remove {name}?", { name: a.name }), text: t("Its key stops working at once. What it has written stays."), action: t("Remove"), danger: true }))) return;
    await change.run(() => api.removeAssistant(a.id));
    await assistants.reload();
  }

  let adding = $state(false);
  let name = $state("");
  let may = $state<"look" | "change">("look");
  let days = $state(90);
  function start() {
    [name, may, days, adding] = ["Claude", "look", 90, true];
  }

  /** A key that was just made. It can't be shown again. */
  let made = $state<{ name: string; key: string }>();
  async function add() {
    const { key } = await api.addAssistant({ name: name.trim(), writes: may === "change", days });
    made = { name: name.trim(), key };
    void assistants.reload();
  }
  /** The company's id as a name for the server in the assistant's settings. */
  const slug = $derived(workspace.me.company.id.toLowerCase().replace(/[^a-z0-9-]+/g, "-") || "workspace");
</script>

<Section title={t("AI assistants")} sub={t("Let an assistant such as Claude find things here and write for you. It sees what you see, and what it changes is written down as yours. The last step, such as sending something to a customer, stays with you.")}>
  {#if assistants.data?.length}
    <List label={t("AI assistants")}>
      {#each assistants.data as a (a.id)}
        <ListItem icon={Bot} title={a.name} sub={about(a)}>
          {#snippet after()}<Button variant="ghost" square aria-label={t("Remove {name}", { name: a.name })} onclick={() => void remove(a)}><Icon name="x" /></Button>{/snippet}
        </ListItem>
      {/each}
    </List>
  {/if}
  <Failure text={change.error ?? assistants.error} />
  <div><Button onclick={start}><Bot class="ui-icon" />{t("Connect an assistant")}</Button></div>
</Section>

<FormDialog bind:open={adding} title={t("Connect an assistant")} action={t("Make a key")} onsave={add}>
  <Field label={t("Name")} help={t("So that you know it in the list.")}><Input bind:value={name} maxlength={100} required /></Field>
  <Choice
    label={t("It may")}
    caption
    bind:value={may}
    options={[{ value: "look", label: t("Only look") }, { value: "change", label: t("Look and change") }]}
    help={may === "look" ? t("It answers questions about what is here.") : t("It can also add and change things, as far as you may yourself.")}
  />
  <Field label={t("The key works for")}>
    <Select bind:value={days} options={[{ value: 30, label: t("30 days") }, { value: 90, label: t("90 days") }, { value: 365, label: t("A year") }, { value: 0, label: t("Until I remove it") }]} />
  </Field>
</FormDialog>

<Dialog bind:open={() => made !== undefined, (open) => { if (!open) made = undefined; }} title={t("Connect {name}", { name: made?.name ?? "" })}>
  {#if made}
    <p>{t("The key is only shown now. Whoever has it can use it as you do, so keep it to yourself.")}</p>
    <CopyField label={t("For Claude Code, run this in a terminal")} rows={4} value={`claude mcp add --transport http ${slug} ${api.assistantUrl} --header "Authorization: Bearer ${made.key}"`} />
    <Section title={t("For another assistant")} level={3} sub={t("Choose a remote MCP server (HTTP) in its settings, with this address and the key as a bearer token.")}>
      <CopyField label={t("Address")} value={api.assistantUrl} />
      <CopyField label={t("Key")} value={made.key} />
    </Section>
  {/if}
  {#snippet foot(close)}<Button variant="primary" onclick={close}>{t("Done")}</Button>{/snippet}
</Dialog>
