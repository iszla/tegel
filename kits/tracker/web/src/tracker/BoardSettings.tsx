import { useRef, useState, type FormEvent, type KeyboardEvent, type PointerEvent } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { ExternalLink, GripVertical, Plus, X } from "lucide-react";
import { api, leaf, type Board, type Category } from "./api";
import { useCatalog } from "./catalog";
import { go } from "./nav";
import { StatusLabel } from "./Status";
import { link } from "../workspace";

// Draft is a column being edited.
type Draft = { key: number; name: string; statuses: string[] };

// Drag is a column being dragged: from its place to the one it would get,
// and how much room it takes.
type Drag = { from: number; to: number; room: number; y: number; dy: number };

// BoardSettings edits a board: its name, which projects it shows, its
// columns of statuses and how rows are grouped. Saving needs the lead role
// on the board's project.
export function BoardSettings({ board, onSaved }: { board: Board; onSaved: () => Promise<void> }) {
  const { t } = useLingui();
  const { projects, statuses, me } = useCatalog();
  const [name, setName] = useState(board.name);
  const [groupBy, setGroupBy] = useState(board.groupBy ?? "");
  const [doneDays, setDoneDays] = useState(board.doneDays ?? 14);
  const simpleFilter = board.filter.field === "project" && !board.filter.children?.length;
  const [shown, setShown] = useState<string[]>(simpleFilter ? (board.filter.values ?? []) : []);
  const [columns, setColumns] = useState<Draft[]>(() => (board.columns ?? []).map((c, key) => ({ key, name: c.name, statuses: c.statuses ?? [] })));
  const nextKey = useRef(columns.length);
  const [drag, setDrag] = useState<Drag | null>(null);
  const list = useRef<HTMLDivElement>(null);
  const [error, setError] = useState("");
  const [confirm, setConfirm] = useState(false);

  const statusOf = (id: string) => statuses.find((s) => s.id === id);
  const columnOf = (id: string) => columns.find((c) => c.statuses.includes(id));
  const setColumn = (key: number, change: Partial<Draft>) => setColumns((list) => list.map((c) => (c.key === key ? { ...c, ...change } : c)));
  const drop = (key: number, id: string) => setColumns((list) => list.map((c) => (c.key === key ? { ...c, statuses: c.statuses.filter((s) => s !== id) } : c)));
  // A status is in one column: putting it here takes it from the other. A
  // column without a name is called what its first status is called.
  const put = (key: number, id: string) =>
    setColumns((list) =>
      list.map((c) =>
        c.key === key ? { ...c, name: c.name.trim() ? c.name : (statusOf(id)?.name ?? ""), statuses: [...c.statuses, id] } : { ...c, statuses: c.statuses.filter((s) => s !== id) },
      ),
    );
  const left = statuses.filter((s) => !columnOf(s.id));
  // addFor gives a status a column, before those for later kinds of work.
  function addFor(id: string) {
    const kinds: Category[] = ["todo", "in_progress", "blocked", "done"];
    const rank = (id: string) => kinds.indexOf(statusOf(id)?.category ?? "todo");
    const found = columns.findIndex((c) => c.statuses.length > 0 && c.statuses.every((x) => rank(x) > rank(id)));
    const at = found < 0 ? columns.length : found;
    setColumns([...columns.slice(0, at), { key: nextKey.current++, name: statusOf(id)?.name ?? "", statuses: [id] }, ...columns.slice(at)]);
  }

  const move = (from: number, to: number) => {
    if (to < 0 || to >= columns.length || to === from) return;
    const next = [...columns];
    next.splice(to, 0, ...next.splice(from, 1));
    setColumns(next);
  };
  // Dragging works with a mouse, a pen and a finger; the list changes when
  // the column is let go.
  const grip = (i: number) => ({
    onPointerDown: (e: PointerEvent<HTMLButtonElement>) => {
      if (e.button !== 0) return;
      e.currentTarget.setPointerCapture(e.pointerId);
      setDrag({ from: i, to: i, room: 0, y: e.clientY + scrolled(list.current), dy: 0 });
    },
    onPointerMove: (e: PointerEvent<HTMLButtonElement>) => {
      if (!drag || !list.current) return;
      // Near the edge of the panel, the rest of the list comes into view.
      const panel = list.current.closest(".panel-body")?.getBoundingClientRect();
      if (panel && e.clientY > panel.bottom - 48) scrollBy(list.current, 12);
      if (panel && e.clientY < panel.top + 48) scrollBy(list.current, -12);
      const dy = e.clientY + scrolled(list.current) - drag.y;
      // It takes the place of each column whose middle it has passed.
      const all = [...list.current.children] as HTMLElement[];
      const it = all[drag.from];
      const top = it.offsetTop + dy;
      let to = drag.from;
      all.forEach((x, n) => {
        const middle = x.offsetTop + x.offsetHeight / 2;
        if (n < drag.from && top < middle) to--;
        if (n > drag.from && top + it.offsetHeight > middle) to++;
      });
      setDrag({ ...drag, to, dy, room: it.offsetHeight + parseFloat(getComputedStyle(list.current).rowGap) });
    },
    onPointerUp: () => {
      if (drag) move(drag.from, drag.to);
      setDrag(null);
    },
    onPointerCancel: () => setDrag(null),
    onKeyDown: (e: KeyboardEvent<HTMLButtonElement>) => {
      const by = { ArrowUp: -1, ArrowDown: 1 }[e.key];
      if (!by) return;
      e.preventDefault();
      move(i, by + i);
      const button = e.currentTarget;
      requestAnimationFrame(() => button.focus()); // moving it in the page drops the focus
    },
  });
  // The others make room where it would land.
  const shift = (i: number) => {
    if (!drag) return undefined;
    if (i === drag.from) return { transform: `translateY(${drag.dy}px)` };
    const by = i > drag.from && i <= drag.to ? -drag.room : i < drag.from && i >= drag.to ? drag.room : 0;
    return { transform: `translateY(${by}px)`, transition: "transform 0.15s" };
  };

  async function save(e: FormEvent) {
    e.preventDefault();
    const empty = columns.find((c) => c.statuses.length === 0);
    if (empty) return setError(t`“${empty.name}” has no status. Give it one, or remove the column.`);
    try {
      await api.updateBoard({
        ...board,
        name,
        groupBy: groupBy as Board["groupBy"],
        doneDays,
        filter: simpleFilter ? leaf("project", ...shown) : board.filter,
        columns: columns.map((c) => ({ name: c.name.trim(), statuses: c.statuses })),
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
          <Trans>Each column shows the tasks with its statuses. The topmost is furthest to the left; drag to change the order.</Trans>
        </span>
        <div className="bset-cols" ref={list}>
          {columns.map((c, i) => (
            <div key={c.key} className={drag?.from === i ? "bset-col dragged" : "bset-col"} style={shift(i)}>
              <div className="bset-col-head">
                <button type="button" className="grip" aria-label={t`Move ${c.name}: drag, or use the arrow keys`} title={t`Drag to move`} {...grip(i)}>
                  <GripVertical className="ic" />
                </button>
                <input
                  className="input"
                  value={c.name}
                  onChange={(e) => setColumn(c.key, { name: e.target.value })}
                  placeholder={t`Column name`}
                  aria-label={t`Column name`}
                  required
                  autoFocus={c.key >= (board.columns ?? []).length && !c.name}
                />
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
                {c.statuses.map((id) => {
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
                })}
                <select className="chip chip-add" value="" aria-label={t`Status for the column`} onChange={(e) => put(c.key, e.target.value)}>
                  <option value="" disabled>
                    {c.statuses.length ? t`Add a status` : t`Choose a status`}
                  </option>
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
            </div>
          ))}
        </div>
        {left.length > 0 && (
          <div className="bset-left">
            <span className="help">
              <Trans>In no column. Tasks with these are shown last, in a column of their own:</Trans>
            </span>
            <div className="chips">
              {left.map((s) => (
                <button key={s.id} type="button" className="chip" aria-label={t`Add a column for ${s.name}`} title={t`Add a column for ${s.name}`} onClick={() => addFor(s.id)}>
                  <Plus className="ic" />
                  {s.name}
                </button>
              ))}
            </div>
          </div>
        )}
        <div className="bset-more">
          <button type="button" className="btn" onClick={() => setColumns([...columns, { key: nextKey.current++, name: "", statuses: [] }])}>
            <Plus className="ic" />
            <Trans>Add column</Trans>
          </button>
          {me.admin && (
            <a className="link" href={link("settings/statuses")} target="_blank" rel="noreferrer">
              <Trans>Manage statuses</Trans>
              <ExternalLink className="ic" />
            </a>
          )}
        </div>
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

// scrolled is how far the panel around the list has been scrolled.
function scrolled(list: HTMLElement | null): number {
  return list?.closest(".panel-body")?.scrollTop ?? 0;
}

function scrollBy(list: HTMLElement, y: number) {
  list.closest(".panel-body")?.scrollBy(0, y);
}
