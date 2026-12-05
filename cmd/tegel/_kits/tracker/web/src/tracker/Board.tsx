import { createContext, useCallback, useContext, useEffect, useMemo, useState, type DragEvent } from "react";
import { and, api, leaf, type Board as BoardT, type BoardView, type Task } from "./api";
import { byId, useCatalog } from "./catalog";
import { FieldValue } from "./FieldValue";
import { useFields } from "./fields";
import { useLive, type LiveEvent } from "./live";
import { usePrefs } from "./prefs";
import { href } from "./nav";
import { useNames } from "./people";
import { Progress } from "./Progress";
import { BoardSettings } from "./BoardSettings";

type ViewColumn = BoardView["columns"] extends (infer C)[] | null ? C : never;

// Board shows a board's columns of cards. Cards move by drag and drop
// (optimistically), and every change anyone makes arrives over live.
export function Board({ id }: { id: string }) {
  const { statuses } = useCatalog();
  const [view, setView] = useState<BoardView | null>(null);
  const [error, setError] = useState("");
  const [editing, setEditing] = useState(false);
  const [dragging, setDragging] = useState("");
  const [prefs, setPrefs] = usePrefs(`board:${id}`, { cardFields: [] as string[] });
  const statusOf = useMemo(() => byId(statuses), [statuses]);

  const load = useCallback(async () => {
    try {
      setView(await api.boardView(id));
      setError("");
    } catch (e) {
      setError((e as Error).message);
    }
  }, [id]);
  useEffect(() => {
    void load();
  }, [load]);

  const columns = useMemo(() => (view?.columns ?? []) as ViewColumn[], [view]);

  // place puts a task into the column holding its status, or removes it.
  const place = useCallback(
    (taskId: string, task: Task | null) => {
      setView((v) => {
        if (!v?.columns) return v;
        const cols = v.columns.map((c) => ({ ...c, cards: (c.cards ?? []).filter((t) => t.id !== taskId) }));
        if (task) {
          const target = cols.find((c) => c.statuses?.includes(task.statusId));
          if (!target) {
            void load(); // a status with no column yet: let the server place it
            return v;
          }
          target.cards = [task, ...target.cards];
        }
        return { ...v, columns: cols };
      });
    },
    [load],
  );

  const refresh = useCallback(
    async (e: LiveEvent) => {
      if (e.topic !== "tasks") return void load(); // board settings or statuses changed
      const have = columns.flatMap((c) => c.cards ?? []).find((t) => t.id === e.id);
      if (have && e.version !== undefined && have.version >= e.version) return; // our own change
      if (!view) return;
      try {
        const [found] = await api.query({ filter: and(view.board.filter, leaf("id", e.id)) });
        place(e.id, found ?? null);
      } catch {
        void load();
      }
    },
    [columns, view, place, load],
  );
  useLive(["tasks", "statuses", `board:${id}`], refresh, load, view?.seq);

  if (error && !view) return <p role="alert">{error}</p>;
  if (!view) return <p className="muted">Loading…</p>;

  const move = async (taskId: string, col: ViewColumn) => {
    const card = columns.flatMap((c) => c.cards ?? []).find((t) => t.id === taskId);
    const status = col.statuses?.[0];
    if (!card || !status || col.statuses?.includes(card.statusId)) return;
    const s = statusOf.get(status);
    place(taskId, { ...card, statusId: status, category: s?.category ?? card.category });
    try {
      const saved = await api.update(taskId, { statusId: status });
      place(taskId, saved);
    } catch (e) {
      setError((e as Error).message);
      void load();
    }
  };

  const board = view.board;
  return (
    <section className="tracker-board">
      <header className="tracker-board-head">
        <h1>{board.name}</h1>
        <a href={href({ name: "boards" })}>All boards</a>
        <button type="button" className="link" onClick={() => setEditing(!editing)}>
          {editing ? "Close settings" : "Settings"}
        </button>
        <CardFields
          projects={[...new Set(columns.flatMap((c) => (c.cards ?? []).map((t) => t.projectId)))]}
          chosen={prefs.cardFields}
          onChange={(cardFields) => setPrefs({ ...prefs, cardFields })}
        />
        {view.truncated && <span className="muted">Showing the first 2000 cards; narrow the filter to see the rest.</span>}
      </header>
      {error && <p role="alert">{error}</p>}
      {editing && (
        <BoardSettings
          board={board as BoardT}
          onSaved={async () => {
            setEditing(false);
            await load();
          }}
        />
      )}
      <CardFieldsContext.Provider value={prefs.cardFields}>
        <Lanes view={view} columns={columns} dragging={dragging} setDragging={setDragging} onMove={move} />
      </CardFieldsContext.Provider>
    </section>
  );
}

// The fields the user shows on this board's cards.
const CardFieldsContext = createContext<string[]>([]);

// CardFields picks which custom fields show on cards: a per-user choice
// for each board.
function CardFields({ projects, chosen, onChange }: { projects: string[]; chosen: string[]; onChange: (ids: string[]) => void }) {
  const fields = useFields(projects);
  const { projects: all } = useCatalog();
  if (fields.size === 0) return null;
  const key = (id: string) => all.find((p) => p.id === id)?.key ?? "";
  return (
    <details className="tracker-columns">
      <summary>Fields on cards</summary>
      {[...fields.values()].map((f) => (
        <label key={f.id}>
          <input type="checkbox" checked={chosen.includes(f.id)} onChange={() => onChange(chosen.includes(f.id) ? chosen.filter((x) => x !== f.id) : [...chosen, f.id])} />{" "}
          {f.name} ({key(f.projectId)})
        </label>
      ))}
    </details>
  );
}

type LaneProps = {
  view: BoardView;
  columns: ViewColumn[];
  dragging: string;
  setDragging: (id: string) => void;
  onMove: (taskId: string, col: ViewColumn) => void;
};

// Lanes groups the cards into rows (by assignee, parent or type), each a
// row of the board's columns.
function Lanes({ view, columns, dragging, setDragging, onMove }: LaneProps) {
  const { types } = useCatalog();
  const typeOf = useMemo(() => byId(types), [types]);
  const groupBy = view.board.groupBy ?? "";
  const cards = useMemo(() => columns.flatMap((c) => c.cards ?? []), [columns]);
  const name = useNames(useMemo(() => [...new Set(cards.map((t) => t.assigneeId).filter(Boolean))], [cards]));
  const parents = useParents(groupBy === "parent" ? cards : []);

  const keyOf = useCallback(
    (t: Task) => (groupBy === "assignee" ? t.assigneeId : groupBy === "parent" ? t.parentId : groupBy === "type" ? t.typeId : ""),
    [groupBy],
  );
  const groups = useMemo(() => {
    const keys = [...new Set(cards.map(keyOf))];
    return keys.sort((a, b) => (a === "" ? 1 : b === "" ? -1 : a.localeCompare(b)));
  }, [cards, keyOf]);
  const label = (k: string) => {
    if (groupBy === "assignee") return k ? name(k) : "Unassigned";
    if (groupBy === "parent") return k ? (parents.get(k) ?? "…") : "No parent";
    if (groupBy === "type") return typeOf.get(k)?.name ?? k;
    return "";
  };

  return (
    <div className="tracker-lanes">
      {groups.map((g) => (
        <div key={g || "-"} className="tracker-lane">
          {groupBy && <h2>{label(g)}</h2>}
          <div className="tracker-columns-row">
            {columns.map((col) => (
              <BoardColumn key={col.name} col={col} cards={(col.cards ?? []).filter((t) => keyOf(t) === g)} dragging={dragging} setDragging={setDragging} onMove={onMove} />
            ))}
          </div>
        </div>
      ))}
      {groups.length === 0 && (
        <div className="tracker-columns-row">
          {columns.map((col) => (
            <BoardColumn key={col.name} col={col} cards={[]} dragging={dragging} setDragging={setDragging} onMove={onMove} />
          ))}
        </div>
      )}
    </div>
  );
}

// useParents looks up the keys and titles of the cards' parents.
function useParents(cards: Task[]): Map<string, string> {
  const [names, setNames] = useState(new Map<string, string>());
  const ids = [...new Set(cards.map((t) => t.parentId).filter(Boolean))].sort().join(",");
  useEffect(() => {
    if (!ids) return;
    void api.query({ filter: leaf("id", ...ids.split(",")) }).then((found) => setNames(new Map(found.map((t) => [t.id, `${t.key} ${t.title}`]))));
  }, [ids]);
  return names;
}

type ColumnProps = {
  col: ViewColumn;
  cards: Task[];
  dragging: string;
  setDragging: (id: string) => void;
  onMove: (taskId: string, col: ViewColumn) => void;
};

function BoardColumn({ col, cards, dragging, setDragging, onMove }: ColumnProps) {
  const [over, setOver] = useState(false);
  return (
    <div
      className={`tracker-col${col.fallback ? " fallback" : ""}${over ? " over" : ""}`}
      onDragOver={(e: DragEvent) => {
        if (!dragging || col.fallback) return;
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={(e: DragEvent) => {
        e.preventDefault();
        setOver(false);
        const id = e.dataTransfer.getData("text/plain");
        if (id) onMove(id, col);
      }}
    >
      <h3>
        {col.name} <span className="muted">{cards.length}</span>
      </h3>
      {cards.map((t) => (
        <Card key={t.id} task={t} onDrag={setDragging} />
      ))}
    </div>
  );
}

function Card({ task, onDrag }: { task: Task; onDrag: (id: string) => void }) {
  const { types } = useCatalog();
  const type = types.find((x) => x.id === task.typeId);
  const name = useNames(task.assigneeId ? [task.assigneeId] : []);
  const chosen = useContext(CardFieldsContext);
  const fields = useFields(chosen.length ? [task.projectId] : []);
  const shown = chosen.map((id) => fields.get(id)).filter((f) => f && (task.fields?.[f.id]?.length ?? 0) > 0);
  return (
    <a
      className="tracker-card"
      href={href({ name: "task", key: task.key })}
      draggable
      style={{ borderLeftColor: type?.color }}
      onDragStart={(e) => {
        e.dataTransfer.setData("text/plain", task.id);
        e.dataTransfer.effectAllowed = "move";
        onDrag(task.id);
      }}
      onDragEnd={() => onDrag("")}
    >
      <span className="muted">{task.key}</span> {task.title}
      <span className="tracker-card-foot">
        {type && <span className="muted">{type.name}</span>}
        {(task.size || task.estimate > 0) && <span className="muted">{task.size || task.estimate}</span>}
        <Progress task={task} />
        {task.blockers > 0 && (
          <span className="tracker-blocked" title="Tasks blocking this one aren't done">
            blocked by {task.blockers}
          </span>
        )}
        {task.assigneeId && <span className="tracker-avatar">{name(task.assigneeId)}</span>}
      </span>
      {shown.length > 0 && (
        <span className="tracker-card-fields">
          {shown.map((f) => (
            <span key={f!.id} title={f!.name}>
              <FieldValue field={f!} values={task.fields?.[f!.id]} />
            </span>
          ))}
        </span>
      )}
    </a>
  );
}
