<!-- @component Writes an email to a customer or one of their contact people. -->
<script lang="ts">
  import { untrack } from "svelte";
  import type { Customer } from "../customers";
  import Field from "../tegel/ui/Field.svelte";
  import FormDialog from "../tegel/ui/FormDialog.svelte";
  import Input from "../tegel/ui/Input.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Notice from "../tegel/ui/Notice.svelte";
  import Select from "../tegel/ui/Select.svelte";
  import Textarea from "../tegel/ui/Textarea.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import { languageName, msg, t, workspace } from "../workspace";
  import { api } from "./api";

  let { customer, onclose }: { customer: Customer; onclose: () => void } = $props();

  // The page fetches the customer again now and then; the email stays as it began.
  const c = untrack(() => customer);
  const { me } = workspace;
  const setup = new Load(api.setup);
  const templates = new Load(api.templates);
  // Everybody with an address; the first contact person is the likeliest.
  const people = [...c.contacts.filter((p) => p.email).map((p) => ({ id: p.id ?? "", name: p.name, email: p.email })), ...(c.email ? [{ id: "", name: c.name, email: c.email }] : [])];
  let chosen = $state(people[0]?.id ?? "");
  let address = $state("");
  let template = $state("");
  let subject = $state("");
  let text = $state("");
  const person = $derived(people.find((p) => p.id === chosen));
  const language = c.language || me.companyLanguage || me.language;

  function use(id: string) {
    const texts = templates.data?.find((x) => x.id === id)?.texts;
    const words = texts?.[language] ?? Object.values(texts ?? {})[0];
    if (!words) return;
    const contact = (person?.id ? person.name : c.kind === "person" ? c.name : "").split(" ")[0];
    // Without a name to greet, "Hello {contact}," becomes "Hello,".
    const fill = (s: string) => (contact ? s : s.replace(/ ?\{contact\}/g, "")).replaceAll("{contact}", contact).replaceAll("{customer}", c.name).replaceAll("{me}", me.name);
    subject = fill(words.subject);
    text = fill(words.text);
  }
  async function save() {
    await api.sendEmail({ customer: c.id, contact: person?.id || undefined, to: person?.email ?? address, subject, text });
    toast.ok(t("Sent"));
  }
</script>

{#if setup.data && templates.data}
  <FormDialog open size="lg" title={t("Email {name}", { name: c.name })} action={t("Send")} onsave={save} {onclose}>
    {#if !setup.data.mail}<Notice tone="warn">{t("Sending email isn't set up for this service yet.")}</Notice>{/if}
    <div class="ui-fields">
      <Field label={t("To")}>
        {#if people.length}<Select bind:value={chosen} options={people.map((p) => ({ value: p.id, label: `${p.name} (${p.email})` }))} />
        {:else}<Input bind:value={address} type="email" required autocomplete="off" />{/if}
      </Field>
      <Field label={t("Template")}>
        <Select bind:value={template} onchange={() => use(template)} options={[{ value: "", label: t(msg("None", "an email template")) }, ...templates.data.map((x) => ({ value: x.id ?? "", label: x.name }))]} />
      </Field>
    </div>
    <Field label={t("Subject")}><Input bind:value={subject} maxlength={200} required autocomplete="off" /></Field>
    <Field label={t("Text")} help={t("Language of the templates: {language}.", { language: languageName(language) })}><Textarea bind:value={text} rows={9} maxlength={20_000} required /></Field>
    <p class="ui-muted">{me.email ? t("Answers go to {email}.", { email: me.email }) : t("Answers go to the company's address. To get them yourself, write your own in Settings.")}</p>
  </FormDialog>
{/if}
