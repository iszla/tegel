<!-- @component The settings section for texts to email. -->
<script lang="ts">
  import Pencil from "@lucide/svelte/icons/pencil";
  import Trash2 from "@lucide/svelte/icons/trash-2";
  import Button from "../tegel/ui/Button.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import { confirm } from "../tegel/ui/confirm.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import List from "../tegel/ui/List.svelte";
  import ListItem from "../tegel/ui/ListItem.svelte";
  import { Action, Load } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Textarea from "../tegel/ui/Textarea.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { languageName, t, workspace } from "../workspace";
  import { api, type Template } from "./api";

  const { me } = workspace;
  const load = new Load(api.templates);
  const templates = $derived(load.data ?? []);
  const change = new Action();
  let editing = $state<Template>();
  let language = $state(me.companyLanguage || me.language);

  async function save(next: Template[]) {
    await api.setTemplates(next);
    await load.reload();
    toast.ok(t("Saved"));
  }
  const saveOne = () => {
    const one = $state.snapshot(editing!);
    return save(one.id ? templates.map((x) => (x.id === one.id ? one : x)) : [...templates, one]);
  };
  async function remove(x: Template) {
    if (await confirm({ title: t("Remove {name}?", { name: x.name }), text: t("Email that has been sent isn't affected."), action: t("Remove"), danger: true })) await change.run(() => save(templates.filter((other) => other.id !== x.id)));
  }
  const written = $derived(editing?.texts[language] ?? { subject: "", text: "" });
  function write(words: Partial<Template["texts"][string]>) {
    if (editing) editing.texts[language] = { ...written, ...words };
  }
</script>

<Section title={t("Email templates")} sub={t("Texts to start from when you email a customer, in the customer's language.")}>
  {#if templates.length}
    <List label={t("Email templates")}>
      {#each templates as x (x.id)}
        <ListItem title={x.name} sub={Object.keys(x.texts).map(languageName).join(", ")}>
          {#snippet after()}
            <Button variant="ghost" square aria-label={t("Change {name}", { name: x.name })} onclick={() => { editing = structuredClone(x); }}><Pencil class="ui-icon" /></Button>
            <Button variant="ghost" square aria-label={t("Remove {name}", { name: x.name })} onclick={() => void remove(x)}><Trash2 class="ui-icon" /></Button>
          {/snippet}
        </ListItem>
      {/each}
    </List>
  {/if}
  <Failure text={change.error ?? load.error} />
  <div><Button onclick={() => { editing = { name: "", texts: {} }; }}><Icon name="plus" />{t("Add a template")}</Button></div>
</Section>

{#if editing}
  <FormDialog open size="lg" title={templates.find((x) => x.id === editing?.id)?.name ?? t("New template")} onsave={saveOne} onclose={() => { editing = undefined; }}>
    <Field label={t("Name")}><Input bind:value={editing.name} maxlength={80} required autofocus autocomplete="off" /></Field>
    <Choice label={t("Language")} bind:value={language} options={me.languages.map((l) => ({ value: l, label: languageName(l) }))} />
    <Field label={t("Subject")}><Input bind:value={() => written.subject, (subject) => write({ subject })} maxlength={200} autocomplete="off" /></Field>
    <Field label={t("Text")} help={t("These are filled in: {contact} with the first name of who it is to, {customer} and {me}.", { contact: "{contact}", customer: "{customer}", me: "{me}" })}>
      <Textarea bind:value={() => written.text, (text) => write({ text })} rows={9} maxlength={20_000} />
    </Field>
  </FormDialog>
{/if}
