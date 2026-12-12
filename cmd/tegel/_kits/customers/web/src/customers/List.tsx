import { useEffect, useState } from "react";
import { Plural, Trans, useLingui } from "@lingui/react/macro";
import { Building2, Download, Plus, Upload, User } from "lucide-react";
import { Avatar, Choice, Empty, Failure, link, MemberSelect, opensRow, PageHead, useFormat, useLoad, useMembers, useQuery, useSlot, useWorkspace } from "../workspace";
import { api, exportUrl, PAGE, type Filter } from "./api";
import { CustomerDialog } from "./CustomerForm";

export function List() {
  const { t } = useLingui();
  const f = useFormat();
  const { can } = useWorkspace();
  const [query, set] = useQuery();
  const { name } = useMembers();
  const filter: Filter = {
    q: query.get("q") ?? "",
    kind: (query.get("kind") as Filter["kind"]) ?? undefined,
    tag: query.get("tag") ?? "",
    owner: query.get("owner") ?? "",
    archived: query.has("archived"),
  };
  const columns = useSlot("customers.column");
  const offset = Number(query.get("from")) || 0;
  const { data, error, reload } = useLoad(() => api.list(filter, offset), query.toString());
  const { data: tags } = useLoad(api.tags);
  const [adding, setAdding] = useState(false);
  const limited = filter.q || filter.kind || filter.tag || filter.owner || filter.archived;
  // Every change of the filter starts from the first page.
  const choose = (change: Record<string, string>) => set({ from: "", ...change });
  const edit = can("customers.edit");
  const total = data?.total ?? 0;
  return (
    <>
      <PageHead title={<Trans>Customers</Trans>} sub={data && <Plural value={total} one="# customer" other="# customers" />}>
        {edit && (
          <a className="btn" href={link("customers/import")}>
            <Upload className="ic" />
            <Trans>Import</Trans>
          </a>
        )}
        {total > 0 && (
          <a className="btn" href={exportUrl(filter)} download>
            <Download className="ic" />
            <Trans>Export</Trans>
          </a>
        )}
        {edit && (
          <button type="button" className="btn btn-primary desk-only" onClick={() => setAdding(true)}>
            <Plus className="ic" />
            <Trans>New customer</Trans>
          </button>
        )}
      </PageHead>
      <div className="toolbar">
        <Find value={filter.q ?? ""} onChange={(q) => choose({ q })} />
        <Choice
          label={t`Type`}
          value={filter.kind ?? ""}
          options={[
            ["", t`All`],
            ["company", t`Companies`],
            ["person", t`Persons`],
          ]}
          onChange={(kind) => choose({ kind })}
        />
        <MemberSelect label={t`Responsible`} value={filter.owner ?? ""} none={t`Everyone's`} onChange={(owner) => choose({ owner })} />
        {(tags?.length || filter.tag) && (
          <select className="input" aria-label={t`Tag`} value={filter.tag} onChange={(e) => choose({ tag: e.target.value })}>
            <option value="">{t`All tags`}</option>
            {[...new Set([...(tags ?? []), filter.tag ?? ""])].filter(Boolean).map((tag) => (
              <option key={tag}>{tag}</option>
            ))}
          </select>
        )}
        <label className="check">
          <input type="checkbox" checked={filter.archived} onChange={(e) => choose({ archived: e.target.checked ? "1" : "" })} />
          <Trans>Archived</Trans>
        </label>
      </div>
      <Failure>{error}</Failure>
      {data && !total && (
        <Empty title={limited ? <Trans>No customers match</Trans> : <Trans>No customers yet</Trans>}>
          {!limited && edit && (
            <>
              <Trans>Add the first one, or import a list you already have.</Trans>
              <br />
              <button type="button" className="btn btn-primary" onClick={() => setAdding(true)}>
                <Plus className="ic" />
                <Trans>New customer</Trans>
              </button>
            </>
          )}
        </Empty>
      )}
      {total > 0 && data && (
        <>
          <table className="tbl">
            <thead>
              <tr>
                <th>
                  <Trans>Name</Trans>
                </th>
                <th className="desk-only">
                  <Trans>City</Trans>
                </th>
                <th className="desk-only">
                  <Trans>Tags</Trans>
                </th>
                {columns.map((s, i) => (
                  <th key={i} className="desk-only r">
                    {s.label && t(s.label)}
                  </th>
                ))}
                <th className="desk-only r">
                  <Trans>Changed</Trans>
                </th>
                <th>
                  <Trans>Responsible</Trans>
                </th>
              </tr>
            </thead>
            <tbody>
              {data.customers.map((c) => (
                <tr key={c.id} {...opensRow}>
                  <td>
                    <a className="row-link" href={link(`customers/${c.id}`)}>
                      <span className="ci">{c.kind === "person" ? <User className="ic" /> : <Building2 className="ic" />}</span>
                      {c.name}
                    </a>
                  </td>
                  <td className="desk-only">{c.city}</td>
                  <td className="desk-only">
                    <span className="tags">
                      {c.tags.map((tag) => (
                        <span key={tag} className="tag">
                          {tag}
                        </span>
                      ))}
                    </span>
                  </td>
                  {columns.map(({ Part }, i) => (
                    <td key={i} className="desk-only r">
                      <Part customer={c} />
                    </td>
                  ))}
                  <td className="desk-only r muted">{f.shortDate(c.updated)}</td>
                  <td>
                    {c.owner && (
                      <>
                        <Avatar id={c.owner} name={name(c.owner)} />
                        <span className="unseen">{name(c.owner)}</span>
                      </>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {total > PAGE && (
            <div className="pages">
              <span>
                <Trans>
                  {f.number(offset + 1)}–{f.number(Math.min(offset + PAGE, total))} of {f.number(total)}
                </Trans>
              </span>
              <button type="button" className="btn" disabled={offset === 0} onClick={() => set({ from: offset > PAGE ? String(offset - PAGE) : "" })}>
                <Trans>Previous</Trans>
              </button>
              <button type="button" className="btn" disabled={offset + PAGE >= total} onClick={() => set({ from: String(offset + PAGE) })}>
                <Trans>Next</Trans>
              </button>
            </div>
          )}
        </>
      )}
      {adding && (
        <CustomerDialog
          onClose={() => {
            setAdding(false);
            void reload();
          }}
        />
      )}
    </>
  );
}

// Find asks a moment after the last key, not at each one.
function Find({ value, onChange }: { value: string; onChange: (q: string) => void }) {
  const { t } = useLingui();
  const [text, setText] = useState(value);
  useEffect(() => setText(value), [value]);
  useEffect(() => {
    if (text.trim() === value) return;
    const wait = window.setTimeout(() => onChange(text.trim()), 250);
    return () => window.clearTimeout(wait);
  });
  return (
    <input type="search" className="input find-in" placeholder={t`Name, number, email…`} aria-label={t`Find customers`} value={text} onChange={(e) => setText(e.target.value)} />
  );
}
