import type { Field } from "./api";
import { useNames } from "./people";
import { PersonPicker } from "./PersonPicker";

// FieldValue shows a custom field's values.
export function FieldValue({ field, values }: { field: Field; values?: string[] | null }) {
  const name = useNames(field.kind === "person" ? (values ?? []) : []);
  if (!values?.length) return null;
  switch (field.kind) {
    case "person":
      return <>{values.map(name).join(", ")}</>;
    case "url":
      return (
        <a href={values[0]} target="_blank" rel="noreferrer noopener">
          {values[0].replace(/^https?:\/\//, "")}
        </a>
      );
    case "multi_select":
      return (
        <>
          {values.map((v) => (
            <span key={v} className="tag" style={{ marginRight: 4 }}>
              {v}
            </span>
          ))}
        </>
      );
    default:
      return <>{values.join(", ")}</>;
  }
}

// FieldEditor edits a custom field; onSave gets the new values ([] clears).
export function FieldEditor({ field, values, onSave }: { field: Field; values: string[]; onSave: (values: string[]) => void }) {
  const one = values[0] ?? "";
  const name = useNames(field.kind === "person" ? values : []);
  switch (field.kind) {
    case "select":
      return (
        <select className="input" value={one} onChange={(e) => onSave(e.target.value ? [e.target.value] : [])} aria-label={field.name}>
          <option value="">—</option>
          {(field.options ?? []).map((o) => (
            <option key={o}>{o}</option>
          ))}
        </select>
      );
    case "multi_select":
      return (
        <span className="checks">
          {(field.options ?? []).map((o) => (
            <label key={o} className="check">
              <input
                type="checkbox"
                checked={values.includes(o)}
                onChange={() => onSave(values.includes(o) ? values.filter((v) => v !== o) : [...values, o])}
              />{" "}
              {o}
            </label>
          ))}
        </span>
      );
    case "person":
      return <PersonPicker value={one} label={name(one)} onPick={(id) => onSave(id ? [id] : [])} />;
    default: {
      const type = field.kind === "number" ? "number" : field.kind === "date" ? "date" : field.kind === "url" ? "url" : "text";
      return (
        <input
          className="input"
          type={type}
          step={type === "number" ? "any" : undefined}
          defaultValue={one}
          key={values.join("\n")}
          aria-label={field.name}
          onBlur={(e) => e.target.value.trim() !== one && onSave(e.target.value.trim() ? [e.target.value.trim()] : [])}
        />
      );
    }
  }
}
