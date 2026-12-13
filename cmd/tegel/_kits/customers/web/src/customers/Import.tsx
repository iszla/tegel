import { useState, type DragEvent } from "react";
import { Plural, Trans, useLingui } from "@lingui/react/macro";
import { Check, FileUp } from "lucide-react";
import { Failure, link, PageHead, useCrumb, useLoad } from "../workspace";
import { api, type Columns, type Imported } from "./api";

const MAX_BYTES = 3_500_000; // the server takes 4 MiB, as JSON

type File = { name: string; text: string };

// Import adds customers from a CSV file: choose it, say where each column
// goes, see what will happen, import.
export function Import() {
  const { t } = useLingui();
  useCrumb(t`Import`);
  const [file, setFile] = useState<File>();
  const [columns, setColumns] = useState<Columns>();
  const [to, setTo] = useState<string[]>([]);
  const [duplicates, setDuplicates] = useState(false);
  const [trial, setTrial] = useState<Imported>();
  const [done, setDone] = useState<Imported>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const run = async (work: () => Promise<void>) => {
    setError("");
    setBusy(true);
    await work().catch((e: Error) => setError(e.message));
    setBusy(false);
  };
  const read = (chosen?: globalThis.File) =>
    chosen &&
    run(async () => {
      if (chosen.size > MAX_BYTES) throw new Error(t`The file is too large. Split it and import the parts.`);
      const text = decode(await chosen.arrayBuffer());
      const found = await api.columns(text);
      setFile({ name: chosen.name, text });
      setColumns(found);
      setTo(found.columns.map((c) => c.to));
    });
  const attempt = (both: boolean) =>
    run(async () => {
      setTrial(await api.import({ file: file!.text, to, duplicates: both, try: true }));
      setDuplicates(both);
    });

  const step = done ? 3 : trial ? 2 : columns ? 1 : 0;
  const steps = [t`Choose file`, t`Match columns`, t`Check`];
  return (
    <div className="narrow">
      <PageHead title={<Trans>Import customers</Trans>} sub={file && columns && <Trans>{file.name} · <Plural value={columns.rows} one="# row" other="# rows" /></Trans>} />
      <ol className="steps">
        {steps.map((s, i) => (
          <li key={s} className={i === step ? "on" : ""} aria-current={i === step ? "step" : undefined}>
            <span>{i < step ? <Check className="ic" /> : i + 1}</span>
            {s}
          </li>
        ))}
      </ol>
      {step === 0 && <Drop busy={busy} onFile={read} />}
      {step === 1 && columns && <Match columns={columns} to={to} onChange={setTo} />}
      {step === 2 && trial && <Report result={trial} duplicates={duplicates} onDuplicates={attempt} />}
      {done && (
        <div className="stack">
          <p>
            <Plural value={done.added} one="# customer was added." other="# customers were added." />
          </p>
          <div>
            <a className="btn btn-primary" href={link("customers")}>
              <Trans>Show customers</Trans>
            </a>
          </div>
        </div>
      )}
      <Failure>{error}</Failure>
      {(step === 1 || step === 2) && (
        <div className="import-foot">
          <button
            type="button"
            className="btn"
            onClick={() => {
              setError("");
              if (step === 2) setTrial(undefined);
              else setColumns(undefined);
            }}
          >
            <Trans>Back</Trans>
          </button>
          {step === 1 ? (
            <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void attempt(false)}>
              <Trans>Next</Trans>
            </button>
          ) : (
            <button
              type="button"
              className="btn btn-primary"
              disabled={busy || !trial?.added}
              onClick={() =>
                void run(async () => {
                  setDone(await api.import({ file: file!.text, to, duplicates, try: false }));
                })
              }
            >
              <Plural value={trial?.added ?? 0} one="Import # customer" other="Import # customers" />
            </button>
          )}
        </div>
      )}
    </div>
  );
}

// decode reads UTF-8, or what Excel in Swedish saves CSV as.
function decode(bytes: ArrayBuffer): string {
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    return new TextDecoder("windows-1252").decode(bytes);
  }
}

function Drop({ busy, onFile }: { busy: boolean; onFile: (f?: globalThis.File) => void }) {
  const [over, setOver] = useState(false);
  const drag = (on: boolean) => (e: DragEvent) => {
    e.preventDefault();
    setOver(on);
  };
  return (
    <label
      className={over ? "drop over" : "drop"}
      onDragOver={drag(true)}
      onDragLeave={drag(false)}
      onDrop={(e) => {
        drag(false)(e);
        onFile(e.dataTransfer.files[0]);
      }}
    >
      <FileUp className="ic" />
      <b>
        <Trans>Choose a CSV file, or drop it here</Trans>
      </b>
      <span className="muted">
        <Trans>Excel and other spreadsheet programs can save as CSV. The first row must name the columns.</Trans>
      </span>
      <input type="file" accept=".csv,.txt,text/csv" disabled={busy} onChange={(e) => onFile(e.target.files?.[0])} />
    </label>
  );
}

function usePlaces(): Record<string, string> {
  const { t } = useLingui();
  return {
    name: t`Name`,
    kind: t`Type`,
    number: t`Company number`,
    vat_number: t`VAT number`,
    email: t`Email`,
    phone: t`Phone`,
    website: t`Website`,
    address: t`Address`,
    postcode: t`Postcode`,
    city: t`City`,
    country: t`Country`,
    tags: t`Tags`,
    contact_name: t`Contact person`,
    contact_title: t`Contact person's title`,
    contact_email: t`Contact person's email`,
    contact_phone: t`Contact person's phone`,
  };
}

function Match({ columns, to, onChange }: { columns: Columns; to: string[]; onChange: (to: string[]) => void }) {
  const { t } = useLingui();
  const places = usePlaces();
  const { data: fields } = useLoad(api.fields);
  const all: [string, string][] = [...columns.places.map((p): [string, string] => [p, places[p] ?? p]), ...(fields ?? []).map((f): [string, string] => [`field:${f.id}`, f.name])];
  return (
    <table className="tbl">
      <thead>
        <tr>
          <th>
            <Trans>Your column</Trans>
          </th>
          <th className="desk-only">
            <Trans>Example</Trans>
          </th>
          <th>
            <Trans>Goes to</Trans>
          </th>
        </tr>
      </thead>
      <tbody>
        {columns.columns.map((c, i) => (
          <tr key={i}>
            <td>{c.name}</td>
            <td className="desk-only muted example">{c.example}</td>
            <td>
              <select
                className="input"
                aria-label={t`Where ${c.name} goes`}
                value={to[i]}
                // A place takes one column, so the one that had it lets go.
                onChange={(e) => onChange(to.map((old, j) => (j === i ? e.target.value : old === e.target.value ? "" : old)))}
              >
                <option value="">{t`Skip`}</option>
                {all.map(([p, name]) => (
                  <option key={p} value={p}>
                    {name}
                  </option>
                ))}
              </select>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function Report({ result, duplicates, onDuplicates }: { result: Imported; duplicates: boolean; onDuplicates: (both: boolean) => void }) {
  const hidden = result.problems + result.duplicates - result.rows.length;
  return (
    <div className="stack">
      <p>
        <Plural value={result.added} one="# customer will be added." other="# customers will be added." />{" "}
        {result.problems > 0 && <Plural value={result.problems} one="# row has a problem and is left out." other="# rows have problems and are left out." />}
      </p>
      {result.duplicates > 0 && (
        <label className="check">
          <input type="checkbox" checked={duplicates} onChange={(e) => onDuplicates(e.target.checked)} />
          <Plural value={result.duplicates} one="Also add # row that looks like a customer you already have" other="Also add # rows that look like customers you already have" />
        </label>
      )}
      {result.rows.length > 0 && (
        <table className="tbl">
          <thead>
            <tr>
              <th>
                <Trans>Row</Trans>
              </th>
              <th>
                <Trans>Name</Trans>
              </th>
              <th>
                <Trans context="about a row">What</Trans>
              </th>
            </tr>
          </thead>
          <tbody>
            {result.rows.map((r) => (
              <tr key={r.row}>
                <td className="num">{r.row}</td>
                <td>{r.name}</td>
                <td className={r.problem ? "form-error" : "muted"}>{r.problem || <Trans>Looks like {r.same}</Trans>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {hidden > 0 && (
        <p className="muted">
          <Plural value={hidden} one="and # more" other="and # more" />
        </p>
      )}
    </div>
  );
}
