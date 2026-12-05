import { useState, type FormEvent } from "react";
import { Plus, X } from "lucide-react";
import { api, leaf, type Board, type Column } from "./api";
import { useCatalog } from "./catalog";
import { go } from "./nav";
import { StatusLabel } from "./Status";

// BoardSettings edits a board: its name, which projects it shows, its
// columns of statuses and how rows are grouped. Saving needs the lead role
// on the board's project.
export function BoardSettings({ board, onSaved }: { board: Board; onSaved: () => Promise<void> }) {
  const { projects, statuses } = useCatalog();
  const [name, setName] = useState(board.name);
  const [groupBy, setGroupBy] = useState(board.groupBy ?? "");
  const [doneDays, setDoneDays] = useState(board.doneDays ?? 14);
  const simpleFilter = board.filter.field === "project" && !board.filter.children?.length;
  const [shown, setShown] = useState<string[]>(simpleFilter ? (board.filter.values ?? []) : []);
  const [columns, setColumns] = useState<Column[]>(board.columns ?? []);
  const [error, setError] = useState("");
  const [confirm, setConfirm] = useState(false);

  const setColumn = (i: number, c: Column) => setColumns(columns.map((x, j) => (j === i ? c : x)));
  const toggleStatus = (i: number, id: string) => {
    const c = columns[i];
    const has = c.statuses?.includes(id);
    // A status lives in one column: taking it moves it here.
    const others = columns.map((x, j) => (j === i ? x : { ...x, statuses: (x.statuses ?? []).filter((s) => s !== id) }));
    others[i] = { ...c, statuses: has ? (c.statuses ?? []).filter((s) => s !== id) : [...(c.statuses ?? []), id] };
    setColumns(others);
  };

  async function save(e: FormEvent) {
    e.preventDefault();
    try {
      await api.updateBoard({
        ...board,
        name,
        groupBy: groupBy as Board["groupBy"],
        doneDays,
        filter: simpleFilter ? leaf("project", ...shown) : board.filter,
        columns: columns.filter((c) => (c.statuses ?? []).length > 0),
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
        <span className="fl">Name</span>
        <input className="input" value={name} onChange={(e) => setName(e.target.value)} required />
      </label>
      <div className="bset-f">
        <span className="fl">Projects</span>
        {simpleFilter ? (
          <div className="checks">
            {projects.map((p) => (
              <label key={p.id} className="check">
                <input
                  type="checkbox"
                  checked={shown.includes(p.id)}
                  onChange={() => setShown(shown.includes(p.id) ? shown.filter((x) => x !== p.id) : [...shown, p.id])}
                />
                {p.name} <span className="key">{p.key}</span>
              </label>
            ))}
          </div>
        ) : (
          <p className="muted">This board has a custom filter, set through the API.</p>
        )}
      </div>
      <div className="bset-f">
        <span className="fl">Columns</span>
        <span className="help">A status sits in one column. Statuses with no column get their own at the end, so nothing disappears.</span>
        {columns.map((c, i) => (
          <div key={i} className="bset-col">
            <div className="bset-col-head">
              <input className="input" value={c.name} onChange={(e) => setColumn(i, { ...c, name: e.target.value })} aria-label="Column name" />
              <button
                type="button"
                className="btn btn-icon btn-ghost"
                aria-label={`Remove column ${c.name}`}
                title="Remove column"
                onClick={() => setColumns(columns.filter((_, j) => j !== i))}
              >
                <X className="ic" />
              </button>
            </div>
            <div className="checks">
              {statuses.map((s) => (
                <label key={s.id} className="check">
                  <input type="checkbox" checked={c.statuses?.includes(s.id) ?? false} onChange={() => toggleStatus(i, s.id)} />
                  <StatusLabel category={s.category} name={s.name} />
                </label>
              ))}
            </div>
          </div>
        ))}
        <button
          type="button"
          className="btn"
          style={{ alignSelf: "flex-start" }}
          onClick={() => setColumns([...columns, { name: "New column", statuses: [] }])}
        >
          <Plus className="ic" />
          Add column
        </button>
      </div>
      <label className="bset-f">
        <span className="fl">Rows</span>
        <select className="input" value={groupBy} onChange={(e) => setGroupBy(e.target.value as typeof groupBy)}>
          <option value="">No grouping</option>
          <option value="assignee">By assignee</option>
          <option value="parent">By parent</option>
          <option value="type">By type</option>
        </select>
      </label>
      <label className="bset-f">
        <span className="fl">Hide done tasks after</span>
        <span style={{ display: "flex", alignItems: "center", gap: 8 }}>
          <input className="input" type="number" min={0} value={doneDays} onChange={(e) => setDoneDays(Number(e.target.value))} style={{ width: 90 }} />
          <span className="muted">days (0: never)</span>
        </span>
      </label>
      <div className="bset-foot">
        <button type="submit" className="btn btn-primary">
          Save board
        </button>
        {confirm ? (
          <>
            <span className="muted" style={{ marginLeft: "auto" }}>
              Delete for everyone?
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
              Delete
            </button>
            <button type="button" className="btn btn-ghost" onClick={() => setConfirm(false)}>
              Keep
            </button>
          </>
        ) : (
          <button type="button" className="btn danger" style={{ marginLeft: "auto" }} onClick={() => setConfirm(true)}>
            Delete board
          </button>
        )}
      </div>
    </form>
  );
}
