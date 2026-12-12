import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type DragEvent } from "react";
import type { MessageDescriptor } from "@lingui/core";
import { msg } from "@lingui/core/macro";
import { Plural, Trans, useLingui } from "@lingui/react/macro";
import { ChevronDown, ChevronRight, Settings2, SlidersHorizontal, X } from "lucide-react";
import { and, api, leaf, type Board as BoardT, type BoardView, type Task } from "./api";
import { Avatar, Progress, TypeIcon } from "./bits";
import { BoardSettings } from "./BoardSettings";
import { byId, useCatalog } from "./catalog";
import { FieldValue } from "./FieldValue";
import { useFields } from "./fields";
import { useCrumb, useEvents, type LiveEvent } from "../workspace";
import { peekHref } from "./nav";
import { useNames } from "./people";
import { usePrefs } from "./prefs";
import { statusIcon } from "./Status";

type ViewColumn = BoardView["columns"] extends (infer C)[] | null ? C : never;
type Rows = "" | "parent" | "assignee" | "type";
const rowLabels: Record<Rows, MessageDescriptor> = { "": msg`No rows`, parent: msg`By parent`, assignee: msg`By assignee`, type: msg`By type` };

// Board shows a board's columns of cards. The headers show once at the
// top; with rows, each group is its own block of column boxes, and the last
// block (or the only one) reaches the bottom of the screen. Cards move by
// drag and drop (optimistically); changes by others arrive over live and
// are highlighted for a moment.
export function Board({ params: { id } }: { params: Record<string, string> }) {
  const { t } = useLingui();
  const { statuses, types } = useCatalog();
  const [view, setView] = useState<BoardView | null>(null);
  const [error, setError] = useState("");
  const [settings, setSettings] = useState(false);
  const [menu, setMenu] = useState(false);
  const [dragging, setDragging] = useState("");
  const [changed, setChanged] = useState<Set<string>>(new Set());
  const [prefs, setPrefs] = usePrefs<{ cardFields: string[]; rows?: Rows; collapsed: string[] }>(`board:${id}`, { cardFields: [], collapsed: [] });
  const statusOf = useMemo(() => byId(statuses), [statuses]);
  const typeOf = useMemo(() => byId(types), [types]);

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
  const cards = useMemo(() => columns.flatMap((c) => c.cards ?? []), [columns]);

  // place puts a task into the column holding its status, or removes it.
  const place = useCallback(
    (taskId: string, task: Task | null) => {
      setView((v) => {
        if (!v?.columns) return v;
        const cols = v.columns.map((c) => ({ ...c, cards: (c.cards ?? []).filter((x) => x.id !== taskId) }));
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

  // Changes from others light up their card for a few seconds.
  const timers = useRef(new Map<string, number>());
  const flash = useCallback((taskId: string) => {
    setChanged((s) => new Set(s).add(taskId));
    window.clearTimeout(timers.current.get(taskId));
    timers.current.set(
      taskId,
      window.setTimeout(
        () =>
          setChanged((s) => {
            const n = new Set(s);
            n.delete(taskId);
            return n;
          }),
        6000,
      ),
    );
  }, []);

  const refresh = useCallback(
    async (e: LiveEvent) => {
      if (e.topic !== "tasks") return void load(); // board settings or statuses changed
      const have = cards.find((x) => x.id === e.id);
      if (have && e.version !== undefined && have.version >= e.version) return; // our own change
      if (!view) return;
      try {
        const [found] = await api.query({ filter: and(view.board.filter, leaf("id", e.id)) });
        place(e.id, found ?? null);
        if (found) flash(e.id);
      } catch {
        void load();
      }
    },
    [cards, view, place, load, flash],
  );
  useEvents(["tasks", "statuses", `board:${id}`], refresh, load, view?.seq);

  const rows: Rows = prefs.rows ?? ((view?.board.groupBy ?? "") as Rows);
  const name = useNames(useMemo(() => [...new Set(cards.map((x) => x.assigneeId).filter(Boolean))], [cards]));
  const parents = useParents(rows === "parent" ? cards : []);
  const keyOf = useCallback((x: Task) => (rows === "assignee" ? x.assigneeId : rows === "parent" ? x.parentId : rows === "type" ? x.typeId : ""), [rows]);
  const groups = useMemo(() => {
    if (!rows) return [""];
    const keys = [...new Set(cards.map(keyOf))];
    return keys.sort((a, b) => (a === "" ? 1 : b === "" ? -1 : a.localeCompare(b)));
  }, [cards, keyOf, rows]);
  const groupLabel = (k: string) => {
    if (rows === "assignee") return k ? name(k) : t`Unassigned`;
    if (rows === "parent") return k ? (parents.get(k)?.title ?? "…") : t`No parent`;
    if (rows === "type") return typeOf.get(k)?.name ?? k;
    return "";
  };

  if (error && !view) return <p role="alert">{error}</p>;
  useCrumb(view?.board.name ?? "");
  if (!view)
    return (
      <p className="muted">
        <Trans>Loading…</Trans>
      </p>
    );

  // Dropping a card sets the column's first status, and in a row grouped by
  // assignee or parent, that row's assignee or parent too.
  const move = async (taskId: string, col: ViewColumn, group: string) => {
    const card = cards.find((x) => x.id === taskId);
    const status = col.statuses?.[0];
    if (!card || !status) return;
    const patch: Parameters<typeof api.update>[1] = {};
    if (!col.statuses?.includes(card.statusId)) patch.statusId = status;
    if (rows === "assignee" && group !== card.assigneeId) patch.assigneeId = group;
    if (rows === "parent" && group && group !== card.parentId) patch.parentId = group;
    if (Object.keys(patch).length === 0) return;
    const s = statusOf.get(patch.statusId ?? card.statusId);
    place(taskId, { ...card, ...patch, category: s?.category ?? card.category });
    try {
      place(taskId, await api.update(taskId, patch));
    } catch (e) {
      setError((e as Error).message);
      void load();
    }
  };
  const collapsed = new Set(prefs.collapsed);
  const toggle = (g: string) => setPrefs({ ...prefs, collapsed: collapsed.has(g) ? prefs.collapsed.filter((x) => x !== g) : [...prefs.collapsed, g] });

  // Grid rows: the headers, then per group a band (with rows) and its cells
  // (unless collapsed). The last row stretches to the bottom.
  const template: string[] = ["auto"];
  for (const g of groups) {
    if (rows) template.push("auto");
    if (!collapsed.has(g) || !rows) template.push("auto");
  }
  template[template.length - 1] = "1fr";
  let line = 1;
  const board = view.board;
  const fieldProjects = [...new Set(cards.map((x) => x.projectId))];

  return (
    <section className="board-page">
      <div className="page-head">
        <div>
          <h1>{board.name}</h1>
          <p className="sub">
            <Plural value={cards.length} one="# task" other="# tasks" />
            {board.doneDays ? (
              <>
                {" · "}
                <Plural value={board.doneDays} one="done tasks stay for # day" other="done tasks stay for # days" />
              </>
            ) : null}
            {view.truncated && (
              <>
                {" · "}
                <Trans>only the first 2,000 are shown</Trans>
              </>
            )}
          </p>
        </div>
        <div className="actions">
          <div className="seg" role="group" aria-label={t`Rows`}>
            {(["", "parent", "assignee"] as Rows[]).map((r) => (
              <button key={r || "none"} type="button" className={rows === r ? "on" : ""} aria-pressed={rows === r} onClick={() => setPrefs({ ...prefs, rows: r })}>
                {t(rowLabels[r])}
              </button>
            ))}
          </div>
          <span className="pick">
            <button type="button" className="btn" onClick={() => setMenu(!menu)} aria-expanded={menu}>
              <SlidersHorizontal className="ic" />
              <Trans>Card fields</Trans>
            </button>
            {menu && <CardFields projects={fieldProjects} chosen={prefs.cardFields} onChange={(cardFields) => setPrefs({ ...prefs, cardFields })} onClose={() => setMenu(false)} />}
          </span>
          <button type="button" className="btn" onClick={() => setSettings(true)}>
            <Settings2 className="ic" />
            <Trans>Board settings</Trans>
          </button>
        </div>
      </div>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      <div className="bgrid" style={{ "--cols": columns.length, gridTemplateRows: template.join(" ") } as CSSProperties}>
        {columns.map((col) => {
          const n = (col.cards ?? []).length;
          const category = statusOf.get(col.statuses?.[0] ?? "")?.category ?? "todo";
          return (
            <div key={col.name} className="col-head">
              <span className={`st ${statusIcon(category)}`} aria-hidden="true" />
              {col.fallback ? (col.statuses ?? []).map((id) => statusOf.get(id)?.name ?? id).join(", ") : col.name}
              <span className="n">{n}</span>
              {col.fallback && (
                <span className="muted" title={t`Tasks in statuses with no column of their own`}>
                  <Trans>(not on the board)</Trans>
                </span>
              )}
            </div>
          );
        })}
        {groups.map((g) => {
          const inGroup = cards.filter((x) => keyOf(x) === g);
          const parts = [];
          if (rows) {
            line++;
            parts.push(
              <div key={`band-${g}`} className="band" style={{ gridRow: line }}>
                <button type="button" className="twist" aria-expanded={!collapsed.has(g)} aria-label={collapsed.has(g) ? t`Expand` : t`Collapse`} onClick={() => toggle(g)}>
                  {collapsed.has(g) ? <ChevronRight className="ic" /> : <ChevronDown className="ic" />}
                </button>
                {rows === "assignee" && <Avatar id={g} name={name(g)} />}
                {rows === "parent" && parents.get(g) && <TypeIcon type={typeOf.get(parents.get(g)!.typeId)} />}
                {rows === "parent" && parents.get(g) && <span className="key">{parents.get(g)!.key}</span>}
                {groupLabel(g)}
                <span className="muted" style={{ fontWeight: 500 }}>
                  {inGroup.length}
                </span>
              </div>,
            );
          }
          if (!rows || !collapsed.has(g)) {
            line++;
            const row = line;
            columns.forEach((col) =>
              parts.push(
                <Cell
                  key={`${g}-${col.name}`}
                  row={row}
                  col={col}
                  cards={(col.cards ?? []).filter((x) => keyOf(x) === g)}
                  changed={changed}
                  dragging={dragging}
                  setDragging={setDragging}
                  cardFields={prefs.cardFields}
                  onMove={(taskId) => void move(taskId, col, g)}
                />,
              ),
            );
          }
          return parts;
        })}
      </div>
      {settings && (
        <aside className="drawer" aria-label={t`Board settings`}>
          <div className="panel-top">
            <b>
              <Trans>Board settings</Trans>
            </b>
            <button type="button" className="btn btn-icon btn-ghost" style={{ marginLeft: "auto" }} aria-label={t`Close`} onClick={() => setSettings(false)}>
              <X className="ic" />
            </button>
          </div>
          <div className="panel-body">
            <BoardSettings
              board={board as BoardT}
              onSaved={async () => {
                setSettings(false);
                await load();
              }}
            />
          </div>
        </aside>
      )}
    </section>
  );
}

// CardFields picks which custom fields show on cards: a per-user choice
// for each board.
function CardFields({ projects, chosen, onChange, onClose }: { projects: string[]; chosen: string[]; onChange: (ids: string[]) => void; onClose: () => void }) {
  const { t } = useLingui();
  const fields = useFields(projects);
  const { projects: all } = useCatalog();
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const away = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && onClose();
    document.addEventListener("mousedown", away);
    return () => document.removeEventListener("mousedown", away);
  }, [onClose]);
  const key = (id: string) => all.find((p) => p.id === id)?.key ?? "";
  return (
    <div className="menu" ref={box} style={{ left: "auto", right: 0 }} role="dialog" aria-label={t`Card fields`}>
      <ul>
        {[...fields.values()].map((f) => (
          <li key={f.id} onMouseDown={(e) => (e.preventDefault(), onChange(chosen.includes(f.id) ? chosen.filter((x) => x !== f.id) : [...chosen, f.id]))}>
            <span className={chosen.includes(f.id) ? "cb on" : "cb"} aria-hidden="true" />
            <span className="menu-label">
              {f.name} <span className="muted">({key(f.projectId)})</span>
            </span>
          </li>
        ))}
        {fields.size === 0 && (
          <li className="muted">
            <Trans>These projects have no custom fields.</Trans>
          </li>
        )}
      </ul>
    </div>
  );
}

// useParents looks up the cards' parents (key, title, type).
function useParents(cards: Task[]): Map<string, Task> {
  const [found, setFound] = useState(new Map<string, Task>());
  const ids = [...new Set(cards.map((x) => x.parentId).filter(Boolean))].sort().join(",");
  useEffect(() => {
    if (!ids) return;
    void api.query({ filter: leaf("id", ...ids.split(",")) }).then((list) => setFound(new Map(list.map((x) => [x.id, x]))));
  }, [ids]);
  return found;
}

type CellProps = {
  row: number;
  col: ViewColumn;
  cards: Task[];
  changed: Set<string>;
  dragging: string;
  setDragging: (id: string) => void;
  cardFields: string[];
  onMove: (taskId: string) => void;
};

function Cell({ row, col, cards, changed, dragging, setDragging, cardFields, onMove }: CellProps) {
  const [over, setOver] = useState(false);
  return (
    <div
      className={`cell${over ? " over" : ""}${col.fallback ? " fallback" : ""}`}
      style={{ gridRow: row }}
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
        if (id) onMove(id);
      }}
    >
      {cards.map((x) => (
        <Card key={x.id} task={x} live={changed.has(x.id)} onDrag={setDragging} cardFields={cardFields} />
      ))}
    </div>
  );
}

function Card({ task, live, onDrag, cardFields }: { task: Task; live: boolean; onDrag: (id: string) => void; cardFields: string[] }) {
  const { t } = useLingui();
  const { types } = useCatalog();
  const type = types.find((x) => x.id === task.typeId);
  const name = useNames(task.assigneeId ? [task.assigneeId] : []);
  const fields = useFields(cardFields.length ? [task.projectId] : []);
  const shown = cardFields.map((id) => fields.get(id)).filter((f) => f && (task.fields?.[f.id]?.length ?? 0) > 0);
  return (
    <a
      className={live ? "card live" : "card"}
      href={peekHref(task.key)}
      draggable
      onDragStart={(e) => {
        e.dataTransfer.setData("text/plain", task.id);
        e.dataTransfer.effectAllowed = "move";
        onDrag(task.id);
      }}
      onDragEnd={() => onDrag("")}
    >
      <span className="card-top">
        <TypeIcon type={type} />
        <span className="key">{task.key}</span>
        {task.blockers > 0 && (
          <span className="hint-blocked" style={{ marginLeft: "auto" }} title={t`Tasks blocking this one aren't done`}>
            <Trans>blocked by {task.blockers}</Trans>
          </span>
        )}
        {live && task.blockers === 0 && (
          <span className="live-tag" style={{ marginLeft: "auto" }}>
            <Trans>changed just now</Trans>
          </span>
        )}
      </span>
      <span className="card-title">{task.title}</span>
      {shown.length > 0 && (
        <span className="card-fields">
          {shown.map((f) => (
            <span key={f!.id} title={f!.name} className="tag">
              <FieldValue field={f!} values={task.fields?.[f!.id]} />
            </span>
          ))}
        </span>
      )}
      <span className="card-foot">
        {(task.size || task.estimate > 0) && <span className="est">{task.size || task.estimate}</span>}
        <Progress task={task} />
        <Avatar id={task.assigneeId} name={name(task.assigneeId)} />
      </span>
    </a>
  );
}
