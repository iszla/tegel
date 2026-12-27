<script lang="ts">
  import Button from "../tegel/ui/Button.svelte";
  import Choice from "../tegel/ui/Choice.svelte";
  import Failure from "../tegel/ui/Failure.svelte";
  import Field from "../tegel/ui/Field.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Action } from "../tegel/ui/load.svelte";
  import Section from "../tegel/ui/Section.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { api } from "./api";
  import { workspace } from "./current.svelte";
  import { languageName, t } from "./language.svelte";

  const { can, reload } = workspace;
  const me = $derived(workspace.me);
  const languages = $derived(me.languages.map((l) => ({ value: l, label: languageName(l) })));
  // svelte-ignore state_referenced_locally (where the fields begin)
  let [email, name, language] = $state([me.email, me.company.name, me.companyLanguage]);
  const mine = new Action();
  const company = new Action();

  const choose = (change: { language?: string; email?: string }) =>
    mine.run(async () => {
      await api.setChoices({ language: me.chosenLanguage, theme: me.theme, email: me.email, ...change });
      await reload();
    });
  async function saveEmail() {
    if (email.trim() !== me.email && (await choose({ email: email.trim() }))) toast.ok(t("Saved"));
  }
  async function saveCompany(event: SubmitEvent) {
    event.preventDefault();
    const saved = await company.run(async () => {
      await api.setCompany({ name, language });
      await reload();
    });
    if (saved) toast.ok(t("Saved"));
  }
</script>

<div class="ui-stack sections">
  <Section title={t("For you")}>
    <div class="ui-stack">
      <Choice label={t("Language")} caption value={me.chosenLanguage} options={[{ value: "", label: t("The company's") }, ...languages]} onchange={(chosen) => void choose({ language: chosen })} />
      <Field label={t("Your email")} help={t("Where you get reminders, and answers to email you send from here.")}>
        <Input bind:value={email} type="email" autocomplete="email" maxlength={200} onblur={() => void saveEmail()} />
      </Field>
      <Failure text={mine.error} />
    </div>
  </Section>
  {#if can("workspace.admin")}
    <Section title={t("For the company")}>
      <form class="ui-stack" onsubmit={saveCompany}>
        <Field label={t("Name")}><Input bind:value={name} maxlength={100} required /></Field>
        <Field label={t("Language")} help={t("For people who haven't chosen their own, and for new customers.")}>
          <Select bind:value={language} options={[{ value: "", label: t("The reader's") }, ...languages]} />
        </Field>
        <Failure text={company.error} />
        <Button type="submit" variant="primary" busy={company.busy}>{t("Save")}</Button>
      </form>
    </Section>
  {/if}
</div>

<style>
  .sections {
    gap: 2rem;
  }
</style>
