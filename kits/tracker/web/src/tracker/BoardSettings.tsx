import { useRef, useState, type FormEvent } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { ArrowDown, ArrowUp, Plus, X } from "lucide-react";
import { api, leaf, newStatusId, type Board, type Category, type Status } from "./api";
import { useCatalog } from "./catalog";
import { go } from "./nav";
import { CategorySelect } from "./Settings";
import { StatusLabel } from "./Status";

// Draft is a column being edited. One with creates gets a status of its own,
// with the column's name, when the board is saved.
type Draft = { key: number; name: string; statuses: string[]; creates?: Category };

// BoardSettings edits a board: its name, which projects it shows, its
// columns of statuses and how rows are grouped. Saving needs the lead role
// on the board's project.
export function BoardSettings({ board, onSaved }: { board: Board; onSaved: () => Promise<void> }) {
  const { t } = useLingui();
  const { projects, statuses, me, reload } = useCatalog();
  const [name, setName] = useState(board.name);
  const [groupBy, setGroupBy] = useState(board.groupBy ?? "");
  const [doneDays, setDoneDays] = useState(board.doneDays ?? 14);
  const simpleFilter = board.filter.field === "project" && !board.filter.children?.length;
  const [shown, setShown] = useState<string[]>(simpleFilter ? (board.filter.values ?? []) : []);
  const [columns, setColumns] = useState<Draft[]>(() => (board.columns ?? []).map((c, key) => ({ key, name: c.name, statuses: c.statuses ?? [] })));
  const nextKey = useRef(columns.length);
  const [error, setError] = useState("");
  const [confirm, setConfirm] = useState(false);

  const statusOf = (id: string) => statuses.find((s) => s.id === id);
  const columnOf = (id: string) => columns.find((c) => c.statuses.includes(id));
  const setColumn = (key: number, change: Partial<Draft>) => setColumns((list) => list.map((c) => (c.key === key ? { ...c, ...change } : c)));
  const drop = (key: number, id: string) => setColumns((list) => list.map((c) => (c.key === key ? { ...c, statuses: c.statuses.filter((s) => s !== id) } : c)));
  // A status is in one column: putting it here takes it from the other.
  const put = (key: number, id: string) =>
    setColumns((list) =>
      list.map((c) => ({ ...c, statuses: c.key === key ? [...c.statuses, id] : c.statuses.filter((s) => s !== id), creates: c.key === key ? undefined : c.creates })),
    );
  const move = (i: number, by: number) =>
    setColumns((list) => {
      const next = [...list];
      [next[i], next[i + by]] = [next[i + by], next[i]];
      return next;
    });
  // A status by the name of a column that is to get one of its own.
  const named = (c: Draft) => (c.creates ? statuses.find((s) => s.name.toLowerCase() === c.name.trim().toLowerCase()) : undefined);
  const left = statuses.filter((s) => !columnOf(s.id) && !columns.some((c) => named(c) === s));
  // A new column goes before those for later kinds of work.
  function add(change: Partial<Draft>, kind: Category) {
    const kinds: Category[] = ["todo", "in_progress", "blocked", "done"];
    const later = (id: string) => kinds.indexOf(statusOf(id)?.category ?? "todo") > kinds.indexOf(kind);
    const found = columns.findIndex((c) => c.statuses.length > 0 && c.statuses.every(later));
    const at = found < 0 ? columns.length : found;
    setColumns([...columns.slice(0, at), { key: nextKey.current++, name: "", statuses: [], ...change }, ...columns.slice(at)]);
  }

  async function save(e: FormEvent) {
    e.preventDefault();
    const empty = columns.find((c) => !c.creates && c.statuses.length === 0);
    if (empty) return setError(t`“${empty.name}” has no status. Give it one, or remove the column.`);
    for (const c of columns) {
      const s = named(c);
      const other = s && columnOf(s.id);
      if (other) return setError(t`The status “${s.name}” is in the column “${other.name}”. Choose another name, or move the status here.`);
    }
    try {
      const known = [...statuses];
      const saved: Draft[] = [];
      for (const c of columns) {
        const own = named(c);
        if (!c.creates || own) {
          saved.push(own ? { ...c, statuses: [own.id] } : c);
          continue;
        }
        const s: Status = { id: newStatusId(c.name, known), name: c.name.trim(), category: c.creates };
        await api.putStatus(s);
        known.push(s);
        setColumn(c.key, { statuses: [s.id], creates: undefined }); // in case saving stops here
        saved.push({ ...c, statuses: [s.id] });
      }
      if (known.length > statuses.length) await reload();
      await api.updateBoard({
        ...board,
        name,
        groupBy: groupBy as Board["groupBy"],
        doneDays,
        filter: simpleFilter ? leaf("project", ...shown) : board.filter,
        columns: saved.map((c) => ({ name: c.name.trim(), statuses: c.statuses })),
      });
      await onSaved();
    } catch (err) {
      setError((err as Error).message);
    }
  }

  return (
    <form className="bset" onSubmit={save}>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      <label className="bset-f">
        <span className="fl">
          <Trans>Name</Trans>
        </span>
        <input className="input" value={name} onChange={(e) => setName(e.target.value)} required />
      </label>
      <div className="bset-f">
        <span className="fl">
          <Trans>Projects</Trans>
        </span>
        {simpleFilter ? (
          <div className="checks">
            {projects.map((p) => (
              <label key={p.id} className="check">
                <input type="checkbox" checked={shown.includes(p.id)} onChange={() => setShown(shown.includes(p.id) ? shown.filter((x) => x !== p.id) : [...shown, p.id])} />
                {p.name} <span className="key">{p.key}</span>
              </label>
            ))}
          </div>
        ) : (
          <p className="muted">
            <Trans>This board has a custom filter, set through the API.</Trans>
          </p>
        )}
      </div>
      <div className="bset-f">
        <span className="fl">
          <Trans>Columns</Trans>
        </span>
        <span className="help">
          <Trans>From left to right. Each column shows the tasks with its statuses.</Trans>
        </span>
        {columns.map((c, i) => (
          <div key={c.key} className="bset-col">
            <div className="bset-col-head">
              <input
                className="input"
                value={c.name}
                onChange={(e) => setColumn(c.key, { name: e.target.value })}
                placeholder={t`Name, such as In review`}
                aria-label={t`Column name`}
                required
                autoFocus={c.key >= (board.columns ?? []).length && !c.name}
              />
              <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Move ${c.name} left`} title={t`Move left`} disabled={i === 0} onClick={() => move(i, -1)}>
                <ArrowUp className="ic" />
              </button>
              <button
                type="button"
                className="btn btn-icon btn-ghost"
                aria-label={t`Move ${c.name} right`}
                title={t`Move right`}
                disabled={i === columns.length - 1}
                onClick={() => move(i, 1)}
              >
                <ArrowDown className="ic" />
              </button>
              <button
                type="button"
                className="btn btn-icon btn-ghost"
                aria-label={t`Remove column ${c.name}`}
                title={t`Remove column`}
                onClick={() => setColumns(columns.filter((x) => x.key !== c.key))}
              >
                <X className="ic" />
              </button>
            </div>
            <div className="chips">
              {named(c) && !columnOf(named(c)!.id) ? (
                <span className="chip">
                  <StatusLabel category={named(c)!.category} name={named(c)!.name} />
                </span>
              ) : c.creates ? (
                <>
                  <span className="muted">
                    <Trans>New status, counts as</Trans>
                  </span>
                  <CategorySelect value={c.creates} label={t`Counts as`} onChange={(creates) => setColumn(c.key, { creates })} />
                </>
              ) : (
                c.statuses.map((id) => {
                  const s = statusOf(id);
                  return (
                    s && (
                      <span key={id} className="chip">
                        <StatusLabel category={s.category} name={s.name} />
                        <button type="button" className="tag-x" aria-label={t`Take ${s.name} out of the column`} onClick={() => drop(c.key, id)}>
                          <X className="ic" />
                        </button>
                      </span>
                    )
                  );
                })
              )}
              <select
                className="chip chip-add"
                value=""
                aria-label={t`Status for the column`}
                onChange={(e) => (e.target.value === "+" ? setColumn(c.key, { creates: "in_progress" }) : put(c.key, e.target.value))}
              >
                <option value="" disabled>
                  {c.creates ? t`Use another status` : t`Add a status`}
                </option>
                {me.admin && !c.creates && c.statuses.length === 0 && <option value="+">{t`A new status`}</option>}
                {statuses
                  .filter((s) => !c.statuses.includes(s.id))
                  .map((s) => {
                    const other = columnOf(s.id)?.name;
                    return (
                      <option key={s.id} value={s.id}>
                        {other ? t`${s.name} (moves from ${other})` : s.name}
                      </option>
                    );
                  })}
              </select>
            </div>
            {!c.creates && c.statuses.length === 0 && (
              <p className="bset-warn">
                <Trans>Without a status the column shows nothing. Give it one, or remove it.</Trans>
              </p>
            )}
          </div>
        ))}
        <button type="button" className="btn" style={{ alignSelf: "flex-start" }} onClick={() => add({ creates: me.admin ? "in_progress" : undefined }, "in_progress")}>
          <Plus className="ic" />
          <Trans>Add column</Trans>
        </button>
        {columns.some((c) => c.creates && !named(c)) && (
          <span className="help">
            <Trans>A new status can be used in all projects.</Trans>
          </span>
        )}
        {left.length > 0 && (
          <div className="bset-left">
            <span className="help">
              <Trans>In no column. Tasks with these are shown last, in a column of their own:</Trans>
            </span>
            <div className="chips">
              {left.map((s) => (
                <button
                  key={s.id}
                  type="button"
                  className="chip"
                  aria-label={t`Add a column for ${s.name}`}
                  title={t`Add a column for ${s.name}`}
                  onClick={() => add({ name: s.name, statuses: [s.id] }, s.category)}
                >
                  <Plus className="ic" />
                  {s.name}
                </button>
              ))}
            </div>
          </div>
        )}
      </div>
      <label className="bset-f">
        <span className="fl">
          <Trans>Rows</Trans>
        </span>
        <select className="input" value={groupBy} onChange={(e) => setGroupBy(e.target.value as typeof groupBy)}>
          <option value="">
            <Trans>No grouping</Trans>
          </option>
          <option value="assignee">
            <Trans>By assignee</Trans>
          </option>
          <option value="parent">
            <Trans>By parent</Trans>
          </option>
          <option value="type">
            <Trans>By type</Trans>
          </option>
        </select>
      </label>
      <label className="bset-f">
        <span className="fl">
          <Trans>Hide done tasks after</Trans>
        </span>
        <span style={{ display: "flex", alignItems: "center", gap: 8 }}>
          <input className="input" type="number" min={0} value={doneDays} onChange={(e) => setDoneDays(Number(e.target.value))} style={{ width: 90 }} />
          <span className="muted">
            <Trans>days (0: never)</Trans>
          </span>
        </span>
      </label>
      <div className="bset-foot">
        <button type="submit" className="btn btn-primary">
          <Trans>Save board</Trans>
        </button>
        {confirm ? (
          <>
            <span className="muted" style={{ marginLeft: "auto" }}>
              <Trans>Delete for everyone?</Trans>
            </span>
            <button
              type="button"
              className="btn danger-solid"
              onClick={async () => {
                try {
                  await api.deleteBoard(board.id);
                  go({ name: "boards" });
                } catch (err) {
                  setError((err as Error).message);
                }
              }}
            >
              <Trans>Delete</Trans>
            </button>
            <button type="button" className="btn btn-ghost" onClick={() => setConfirm(false)}>
              <Trans>Keep</Trans>
            </button>
          </>
        ) : (
          <button type="button" className="btn danger" style={{ marginLeft: "auto" }} onClick={() => setConfirm(true)}>
            <Trans>Delete board</Trans>
          </button>
        )}
      </div>
    </form>
  );
}
