import { useState, type FormEvent } from "react";
import { api, leaf, type Board, type Column } from "./api";
import { useCatalog } from "./catalog";
import { go } from "./nav";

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
    <form className="tracker-board-settings" onSubmit={save}>
      {error && <p role="alert">{error}</p>}
      <label>
        Name <input value={name} onChange={(e) => setName(e.target.value)} required />
      </label>
      {simpleFilter ? (
        <fieldset>
          <legend>Projects on this board</legend>
          {projects.map((p) => (
            <label key={p.id} className="inline">
              <input
                type="checkbox"
                checked={shown.includes(p.id)}
                onChange={() => setShown(shown.includes(p.id) ? shown.filter((x) => x !== p.id) : [...shown, p.id])}
              />{" "}
              {p.key}
            </label>
          ))}
        </fieldset>
      ) : (
        <p className="muted">This board has a custom filter (set through the API).</p>
      )}
      <fieldset>
        <legend>Columns</legend>
        {columns.map((c, i) => (
          <div key={i} className="tracker-col-edit">
            <input value={c.name} onChange={(e) => setColumn(i, { ...c, name: e.target.value })} aria-label="Column name" />
            {statuses.map((s) => (
              <label key={s.id} className="inline">
                <input type="checkbox" checked={c.statuses?.includes(s.id) ?? false} onChange={() => toggleStatus(i, s.id)} /> {s.name}
              </label>
            ))}
            <button type="button" className="link danger" onClick={() => setColumns(columns.filter((_, j) => j !== i))}>
              Remove
            </button>
          </div>
        ))}
        <button type="button" className="link" onClick={() => setColumns([...columns, { name: "New column", statuses: [] }])}>
          Add column
        </button>
        <p className="muted">Tasks in statuses with no column show in extra columns at the end, so nothing disappears.</p>
      </fieldset>
      <label>
        Rows{" "}
        <select value={groupBy} onChange={(e) => setGroupBy(e.target.value as typeof groupBy)}>
          <option value="">No grouping</option>
          <option value="assignee">By assignee</option>
          <option value="parent">By parent</option>
          <option value="type">By type</option>
        </select>
      </label>
      <label>
        Hide done tasks after <input type="number" min={0} value={doneDays} onChange={(e) => setDoneDays(Number(e.target.value))} style={{ width: "5em" }} />{" "}
        days (0: never)
      </label>
      <button type="submit">Save board</button>{" "}
      <button
        type="button"
        className="link danger"
        onClick={async () => {
          try {
            await api.deleteBoard(board.id);
            go({ name: "boards" });
          } catch (err) {
            setError((err as Error).message);
          }
        }}
      >
        Delete board
      </button>
    </form>
  );
}
