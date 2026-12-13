import { useState } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import type { Customer } from "../customers";
import { Field, FormDialog, languageName, useLoad, useToast, useWorkspace } from "../workspace";
import { api } from "./api";

// EmailDialog writes an email to a customer or one of their contact people.
export function EmailDialog({ customer: c, onClose, onSent }: { customer: Customer; onClose: () => void; onSent: () => void }) {
  const { t } = useLingui();
  const { me } = useWorkspace();
  const toast = useToast();
  const { data: setup } = useLoad(api.setup);
  const { data: templates } = useLoad(api.templates);
  // Everybody with an address; the first contact person is the likeliest.
  const to = [...c.contacts.filter((p) => p.email).map((p) => ({ key: p.id ?? "", name: p.name, email: p.email })), ...(c.email ? [{ key: "", name: c.name, email: c.email }] : [])];
  const [chosen, setChosen] = useState(to[0]?.key ?? "");
  const [subject, setSubject] = useState("");
  const [text, setText] = useState("");
  const language = c.language || me.companyLanguage || me.language;
  if (!setup || !templates) return null;
  const person = to.find((p) => p.key === chosen);

  function use(id: string) {
    const texts = templates?.find((x) => x.id === id)?.texts;
    const words = texts?.[language] ?? Object.values(texts ?? {})[0];
    if (!words) return;
    const contact = (person?.key ? person.name : c.kind === "person" ? c.name : "").split(" ")[0];
    // Without a name to greet, "Hello {contact}," becomes "Hello,".
    const fill = (s: string) => (contact ? s : s.replace(/ ?\{contact\}/g, "")).replaceAll("{contact}", contact).replaceAll("{customer}", c.name).replaceAll("{me}", me.name);
    setSubject(fill(words.subject));
    setText(fill(words.text));
  }
  return (
    <FormDialog
      wide
      title={t`Email ${c.name}`}
      action={<Trans>Send</Trans>}
      onClose={onClose}
      onSave={async (form) => {
        await api.sendEmail({ customer: c.id, contact: person?.key || undefined, to: person?.email ?? String(form.get("to")), subject, text });
        toast(t`Sent`);
        onSent();
      }}
    >
      {!setup.mail && (
        <div className="notice">
          <Trans>Sending email isn't set up for this service yet.</Trans>
        </div>
      )}
      <div className="two">
        <Field label={t`To`}>
          {(id) =>
            to.length > 0 ? (
              <select id={id} className="input" value={chosen} onChange={(e) => setChosen(e.target.value)}>
                {to.map((p) => (
                  <option key={p.key} value={p.key}>
                    {p.name} ({p.email})
                  </option>
                ))}
              </select>
            ) : (
              <input id={id} className="input" name="to" type="email" required autoComplete="off" />
            )
          }
        </Field>
        <Field label={t`Template`}>
          {(id) => (
            <select id={id} className="input" defaultValue="" onChange={(e) => use(e.target.value)}>
              <option value="">{t({ message: "None", context: "an email template" })}</option>
              {templates.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.name}
                </option>
              ))}
            </select>
          )}
        </Field>
      </div>
      <Field label={t`Subject`}>{(id) => <input id={id} className="input" value={subject} onChange={(e) => setSubject(e.target.value)} maxLength={200} required autoComplete="off" />}</Field>
      <Field label={t`Text`} help={t`Language of the templates: ${languageName(language)}.`}>
        {(id) => <textarea id={id} className="input" rows={9} value={text} onChange={(e) => setText(e.target.value)} maxLength={20_000} required />}
      </Field>
      <p className="help">{me.email ? <Trans>Answers go to {me.email}.</Trans> : <Trans>Answers go to the company's address. To get them yourself, write your own in Settings.</Trans>}</p>
    </FormDialog>
  );
}
