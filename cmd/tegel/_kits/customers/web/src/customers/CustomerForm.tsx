import { useEffect, useState } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { Choice, Field, FormDialog, go, languageName, link, MemberSelect, useLoad, useToast, useWorkspace } from "../workspace";
import { api, type Customer, type Like, type OwnField } from "./api";

// CustomerDialog adds a customer, or changes the one given.
export function CustomerDialog({ customer, onClose, onSaved }: { customer?: Customer; onClose: () => void; onSaved?: () => Promise<void> }) {
  const { t } = useLingui();
  const { me } = useWorkspace();
  const toast = useToast();
  const [kind, setKind] = useState(customer?.kind ?? "company");
  const [owner, setOwner] = useState(customer ? customer.owner : me.id);
  const [seen, setSeen] = useState({ name: "", number: "", email: "" });
  const { data: fields } = useLoad(api.fields);
  const same = useLike(seen, customer);
  const person = kind === "person";
  const note = (key: keyof typeof seen) => (e: { target: { value: string } }) => setSeen((s) => ({ ...s, [key]: e.target.value }));

  async function save(form: FormData) {
    // What isn't on the form in this kind is kept out, not sent half.
    const text = (name: string) => String(form.get(name) ?? "").trim();
    const values: Record<string, string> = {};
    for (const f of fields ?? []) if (text(f.id)) values[f.id] = text(f.id);
    const body = {
      kind,
      owner,
      values,
      name: text("name"),
      number: text("number"),
      vatNumber: text("vatNumber"),
      email: text("email"),
      phone: text("phone"),
      website: text("website"),
      address: text("address"),
      postcode: text("postcode"),
      city: text("city"),
      country: text("country"),
      language: text("language"),
      tags: text("tags").split(","),
    };
    if (customer) {
      await api.update(customer.id, { ...body, version: customer.version });
      await onSaved?.();
      toast(t`Saved`);
    } else {
      const { id } = await api.create(body);
      toast(t`Customer added`);
      go(`customers/${id}`);
    }
  }

  if (!fields) return null;
  const input = (name: string, label: string, value = "", props: React.InputHTMLAttributes<HTMLInputElement> = {}) => (
    <Field label={label}>{(id) => <input id={id} className="input" name={name} defaultValue={value} autoComplete="off" {...props} />}</Field>
  );
  return (
    <FormDialog wide title={customer ? t`Edit customer` : t`New customer`} onClose={onClose} onSave={save}>
      <Choice
        label={t`Type`}
        value={kind}
        options={[
          ["company", t`Company`],
          ["person", t({ message: "Person", context: "a kind of customer" })],
        ]}
        onChange={setKind}
      />
      {input("name", t`Name`, customer?.name, { required: true, autoFocus: true, maxLength: 200, onChange: note("name") })}
      {same.length > 0 && (
        <div className="notice" role="status">
          <div>
            <Trans>This looks like a customer you already have:</Trans>{" "}
            {same.map((s, i) => (
              <span key={s.id}>
                {i > 0 && ", "}
                <a className="link" href={link(`customers/${s.id}`)} target="_blank" rel="noreferrer">
                  {s.name}
                </a>
                {s.archived && (
                  <>
                    {" "}
                    (<Trans>archived</Trans>)
                  </>
                )}
              </span>
            ))}
          </div>
        </div>
      )}
      {!person && (
        <div className="two">
          {input("number", t`Company number`, customer?.number, { placeholder: "556000-0000", onChange: note("number") })}
          {input("vatNumber", t`VAT number`, customer?.vatNumber, { placeholder: "SE556000000001" })}
        </div>
      )}
      <div className="two">
        {input("email", t`Email`, customer?.email, { type: "email", onChange: note("email") })}
        {input("phone", t`Phone`, customer?.phone, { type: "tel" })}
      </div>
      <details className="more" open={Boolean(customer)}>
        <summary>
          <Trans>More about the customer</Trans>
        </summary>
        <div className="more-in">
          <Field label={t`Address`}>{(id) => <textarea id={id} className="input" name="address" rows={2} defaultValue={customer?.address} />}</Field>
          <div className="two">
            {input("postcode", t`Postcode`, customer?.postcode)}
            {input("city", t`City`, customer?.city)}
          </div>
          <div className="two">
            {input("country", t`Country (two letters)`, customer?.country ?? "SE", { maxLength: 2 })}
            <Field label={t`Language for what they are sent`}>
              {(id) => (
                <select id={id} className="input" name="language" defaultValue={customer?.language}>
                  <option value="">{t`The company's`}</option>
                  {me.languages.map((l) => (
                    <option key={l} value={l}>
                      {languageName(l)}
                    </option>
                  ))}
                </select>
              )}
            </Field>
          </div>
          <div className="two">
            {input("website", t`Website`, customer?.website)}
            <Field label={t`Responsible`}>{(id) => <MemberSelect id={id} value={owner} none={t`Nobody`} onChange={setOwner} />}</Field>
          </div>
          <Field label={t`Tags`} help={t`Separate them with commas.`}>
            {(id) => <input id={id} className="input" name="tags" defaultValue={customer?.tags.join(", ")} autoComplete="off" />}
          </Field>
          {fields.map((f) => (
            <OwnInput key={f.id} field={f} value={customer?.values[f.id] ?? ""} />
          ))}
        </div>
      </details>
    </FormDialog>
  );
}

function OwnInput({ field, value }: { field: OwnField; value: string }) {
  return (
    <Field label={field.name}>
      {(id) =>
        field.kind === "choice" ? (
          <select id={id} className="input" name={field.id} defaultValue={value}>
            <option value="" />
            {/* A value that is no longer a choice stays until it is changed. */}
            {[...new Set([...field.choices, value])].filter(Boolean).map((c) => (
              <option key={c}>{c}</option>
            ))}
          </select>
        ) : (
          <input id={id} className="input" name={field.id} type={field.kind === "date" ? "date" : "text"} inputMode={field.kind === "number" ? "decimal" : undefined} defaultValue={value} autoComplete="off" />
        )
      }
    </Field>
  );
}

// useLike looks for customers with the same name, number or email while a
// new one is written.
function useLike(seen: { name: string; number: string; email: string }, self?: Customer) {
  const [found, setFound] = useState<Like[]>([]);
  const { name, number, email } = seen;
  useEffect(() => {
    if (!name.trim() && !number.trim() && !email.trim()) {
      setFound([]);
      return;
    }
    let current = true;
    const wait = window.setTimeout(() => {
      api.like({ name, number, email }).then(
        (f) => current && setFound(f.filter((c) => c.id !== self?.id)),
        () => undefined, // only a hint
      );
    }, 300);
    return () => {
      current = false;
      window.clearTimeout(wait);
    };
  }, [name, number, email, self?.id]);
  return found;
}
