import { useState } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { ArrowDown, ArrowUp, Pencil, Plus, Trash2 } from "lucide-react";
import { Empty, Failure, Field, FormDialog, useLoad } from "../workspace";
import { api, type OwnField } from "./api";

// Fields is the settings section for the company's own fields.
export function Fields() {
  const { t } = useLingui();
  const { data, error, reload } = useLoad(api.fields);
  const [editing, setEditing] = useState<OwnField>();
  const [removing, setRemoving] = useState<OwnField>();
  const [refused, setRefused] = useState("");
  if (!data) return <Failure>{error}</Failure>;
  const fields = data;
  const kinds: Record<OwnField["kind"], string> = { text: t`Text`, number: t({ message: "Number", context: "a kind of field" }), date: t`Date`, choice: t`Choice` };
  const save = async (next: OwnField[]) => {
    await api.setFields(next);
    await reload();
  };
  const move = async (i: number, by: number) => {
    const next = [...fields];
    [next[i], next[i + by]] = [next[i + by], next[i]];
    setRefused("");
    await save(next).catch((e: Error) => setRefused(e.message));
  };
  return (
    <div className="stack">
      <p className="muted">
        <Trans>Your own fields show on every customer, and can be imported and exported.</Trans>
      </p>
      {fields.length > 0 ? (
        <div className="list">
          {fields.map((f, i) => (
            <div className="row" key={f.id}>
              <span className="title">{f.name}</span>
              <span className="tag">{kinds[f.kind]}</span>
              <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Move ${f.name} up`} disabled={i === 0} onClick={() => void move(i, -1)}>
                <ArrowUp className="ic" />
              </button>
              <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Move ${f.name} down`} disabled={i === fields.length - 1} onClick={() => void move(i, 1)}>
                <ArrowDown className="ic" />
              </button>
              <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Edit ${f.name}`} onClick={() => setEditing(f)}>
                <Pencil className="ic" />
              </button>
              <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Remove ${f.name}`} onClick={() => setRemoving(f)}>
                <Trash2 className="ic" />
              </button>
            </div>
          ))}
        </div>
      ) : (
        <Empty title={<Trans>No fields of your own yet</Trans>} />
      )}
      <Failure>{refused}</Failure>
      <div>
        <button type="button" className="btn" onClick={() => setEditing({ id: "", name: "", kind: "text", choices: [] })}>
          <Plus className="ic" />
          <Trans>Add a field</Trans>
        </button>
      </div>
      {editing && <FieldDialog field={editing} kinds={kinds} onClose={() => setEditing(undefined)} onSave={(f) => save(f.id ? fields.map((o) => (o.id === f.id ? f : o)) : [...fields, f])} />}
      {removing && (
        <FormDialog danger title={t`Remove ${removing.name}?`} action={<Trans>Remove</Trans>} onClose={() => setRemoving(undefined)} onSave={() => save(fields.filter((f) => f.id !== removing.id))}>
          <p>
            <Trans>What is written in it is deleted from every customer.</Trans>
          </p>
        </FormDialog>
      )}
    </div>
  );
}

function FieldDialog({ field, kinds, onClose, onSave }: { field: OwnField; kinds: Record<OwnField["kind"], string>; onClose: () => void; onSave: (f: OwnField) => Promise<void> }) {
  const { t } = useLingui();
  const [kind, setKind] = useState(field.kind);
  return (
    <FormDialog
      title={field.id ? field.name : t`New field`}
      onClose={onClose}
      onSave={(form) => onSave({ id: field.id, kind, name: String(form.get("name")), choices: kind === "choice" ? String(form.get("choices")).split("\n") : [] })}
    >
      <Field label={t`Name`}>{(id) => <input id={id} className="input" name="name" defaultValue={field.name} maxLength={60} required autoFocus autoComplete="off" />}</Field>
      <Field label={t`Type`} help={field.id ? t`A field keeps its type.` : undefined}>
        {(id) => (
          <select id={id} className="input" value={kind} disabled={Boolean(field.id)} onChange={(e) => setKind(e.target.value as OwnField["kind"])}>
            {Object.entries(kinds).map(([k, name]) => (
              <option key={k} value={k}>
                {name}
              </option>
            ))}
          </select>
        )}
      </Field>
      {kind === "choice" && (
        <Field label={t`Choices`} help={t`One on each line.`}>
          {(id) => <textarea id={id} className="input" name="choices" rows={5} defaultValue={field.choices.join("\n")} required />}
        </Field>
      )}
    </FormDialog>
  );
}
