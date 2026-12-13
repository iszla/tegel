import { useEffect, useState, type DragEvent } from "react";
import { Plural, Trans, useLingui } from "@lingui/react/macro";
import { CalendarCheck, List, Plus, SquareKanban, ThumbsDown, Trophy } from "lucide-react";
import { Avatar, Choice, daysFromNow, Empty, Failure, go, link, PageHead, useFormat, useLive, useLoad, useMembers, useQuery, useToast, useWorkspace } from "../workspace";
import { api, PAGE, TOPIC, type Board, type Deal, type DealFilter, type FollowUp, type Stage } from "./api";
import { DealDialog, LostDialog, useReason } from "./DealForm";
import { DealPanel } from "./DealPanel";

// Deals is the page with the board, or the list, and the deal in the
// address (?deal=) in a panel to the right.
export function Deals() {
  const { t } = useLingui();
  const { me, can } = useWorkspace();
  const [query, set] = useQuery();
  const mine = query.has("mine");
  const list = query.has("list");
  const open = query.get("deal");
  const [adding, setAdding] = useState(false);
  const [version, setVersion] = useState(0); // a change made in the panel
  return (
    <>
      <PageHead title={<Trans>Deals</Trans>}>
        <Choice
          label={t`Whose`}
          value={mine ? "me" : ""}
          options={[
            ["", t`Everyone's`],
            ["me", t`Mine`],
          ]}
          onChange={(v) => set({ mine: v && "1", from: "" })}
        />
        <Choice
          label={t`Show as`}
          value={list ? "list" : ""}
          options={[
            [
              "",
              <>
                <SquareKanban className="ic" />
                <Trans context="open deals">Board</Trans>
              </>,
            ],
            [
              "list",
              <>
                <List className="ic" />
                <Trans>List</Trans>
              </>,
            ],
          ]}
          onChange={(v) => set({ list: v && "1", from: "", status: "" })}
        />
        {can("crm.edit") && (
          <button type="button" className="btn btn-primary desk-only" onClick={() => setAdding(true)}>
            <Plus className="ic" />
            <Trans>New deal</Trans>
          </button>
        )}
      </PageHead>
      {list ? <DealList owner={mine ? me.id : ""} version={version} /> : <BoardView owner={mine ? me.id : ""} version={version} onAdd={() => setAdding(true)} />}
      {open && <DealPanel key={open} id={open} onClose={() => set({ deal: "" })} onChanged={() => setVersion((v) => v + 1)} />}
      {adding && <DealDialog onClose={() => setAdding(false)} />}
    </>
  );
}

// useOpen opens a deal over the page, whose filters stay in the address.
function useOpen() {
  const [query] = useQuery();
  return (id: string) => {
    const q = new URLSearchParams(query);
    q.set("deal", id);
    return `deals?${q}`;
  };
}

const sum = (deals: Deal[]) => {
  const by = new Map<string, number>();
  for (const d of deals) by.set(d.currency, (by.get(d.currency) ?? 0) + d.value);
  return [...by];
};

function BoardView({ owner, version, onAdd }: { owner: string; version: number; onAdd: () => void }) {
  const { t } = useLingui();
  const f = useFormat();
  const toast = useToast();
  const { can } = useWorkspace();
  const { data, error, reload } = useLoad(() => api.board(owner), `${owner} ${version}`);
  useLive(TOPIC, () => void reload());
  // What is shown: the server's board, with a card where it was just dropped.
  const [board, setBoard] = useState<Board>();
  useEffect(() => setBoard(data), [data]);
  const [dragged, setDragged] = useState<Deal>();
  const [over, setOver] = useState("");
  const [losing, setLosing] = useState<Deal>();
  const edit = can("crm.edit");
  if (!board) return <Failure>{error}</Failure>;

  async function move(d: Deal, status: "open" | "won", stage = d.stage) {
    if (status === "open" && stage === d.stage) return;
    setBoard((b) => b && { ...b, deals: status === "won" ? b.deals.filter((x) => x.id !== d.id) : b.deals.map((x) => (x.id === d.id ? { ...x, stage } : x)) });
    try {
      await api.move(d.id, { status, stage });
      if (status === "won") toast(t`Won: ${d.name}`, () => void api.move(d.id, { status: "open", stage: d.stage }).then(reload, (e) => toast(e.message)));
    } catch (e) {
      toast((e as Error).message);
    }
    await reload();
  }
  // target makes an element take the dragged card.
  const target = (id: string, drop: (d: Deal) => void) => ({
    onDragOver: (e: DragEvent) => {
      if (!dragged) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = "move";
      if (over !== id) setOver(id);
    },
    onDragLeave: (e: DragEvent) => {
      if (!e.currentTarget.contains(e.relatedTarget as Node)) setOver("");
    },
    onDrop: (e: DragEvent) => {
      e.preventDefault();
      setOver("");
      if (dragged) drop(dragged);
      setDragged(undefined);
    },
  });
  return (
    <>
      <Failure>{error}</Failure>
      {board.deals.length === 0 && (
        <Empty title={owner ? <Trans>You have no open deals</Trans> : <Trans>No open deals</Trans>}>
          {edit && (
            <button type="button" className="btn btn-primary" onClick={onAdd}>
              <Plus className="ic" />
              <Trans>New deal</Trans>
            </button>
          )}
        </Empty>
      )}
      {board.deals.length > 0 && (
        <div className="deal-board" style={{ "--stages": board.stages.length } as React.CSSProperties}>
          {board.stages.map((s) => {
            const deals = board.deals.filter((d) => d.stage === s.id);
            return (
              <section key={s.id} className={over === s.id ? "lane over" : "lane"} aria-label={s.name} {...target(s.id, (d) => void move(d, "open", s.id))}>
                <header>
                  <h2>{s.name}</h2>
                  <span className="muted num">{deals.length}</span>
                  <span className="lane-sum num">{sum(deals).map(([c, v]) => f.money(v, c, true)).join(" + ")}</span>
                </header>
                <div className="lane-cards">
                  {deals.map((d) => (
                    <Card key={d.id} deal={d} drag={edit} dragging={dragged?.id === d.id} onDrag={setDragged} />
                  ))}
                </div>
              </section>
            );
          })}
        </div>
      )}
      {edit && board.deals.length > 0 && (
        <div className="outcomes desk-only">
          <div className={over === "won" ? "outcome win over" : "outcome win"} {...target("won", (d) => void move(d, "won"))}>
            <Trophy className="ic" />
            <Trans>Won</Trans>
            <span className="sm">
              <Plural value={board.won} one="# this month" other="# this month" />
            </span>
          </div>
          <div className={over === "lost" ? "outcome lose over" : "outcome lose"} {...target("lost", setLosing)}>
            <ThumbsDown className="ic" />
            <Trans>Lost</Trans>
            <span className="sm">
              <Plural value={board.lost} one="# this month" other="# this month" />
            </span>
          </div>
        </div>
      )}
      {losing && <LostDialog deal={losing} onClose={() => setLosing(undefined)} onLost={() => void reload()} />}
    </>
  );
}

function Card({ deal: d, drag, dragging, onDrag }: { deal: Deal; drag: boolean; dragging: boolean; onDrag: (d?: Deal) => void }) {
  const f = useFormat();
  const { name } = useMembers();
  const to = useOpen();
  return (
    <a
      className={dragging ? "deal-card dragging" : "deal-card"}
      href={link(to(d.id))}
      draggable={drag}
      onDragStart={(e) => {
        e.dataTransfer.effectAllowed = "move";
        e.dataTransfer.setData("text/plain", d.name);
        onDrag(d);
      }}
      onDragEnd={() => onDrag(undefined)}
    >
      <b>{d.name}</b>
      <span className="muted sm">{d.customerName}</span>
      <span className="deal-foot">
        <span className="num">{f.money(d.value, d.currency)}</span>
        {d.closes && <span className={daysFromNow(d.closes) < 0 ? "late sm" : "muted sm"}>{f.shortDate(d.closes)}</span>}
        <Avatar id={d.owner} name={name(d.owner)} />
      </span>
      <Next next={d.next} more={d.more} />
    </a>
  );
}

// Next is the line about what happens next with a deal.
export function Next({ next, more }: { next?: FollowUp; more: number }) {
  const f = useFormat();
  const late = next && daysFromNow(next.due) < 0;
  return (
    <span className={`deal-next${late ? " late" : ""}${next ? "" : " muted"}`}>
      <CalendarCheck className="ic" />
      <span>{next ? `${Math.abs(daysFromNow(next.due)) <= 1 ? f.ago(next.due) : f.shortDate(next.due)}: ${next.what}` : <Trans>Nothing planned</Trans>}</span>
      {more > 0 && <span className="tag">+{more}</span>}
    </span>
  );
}

// StageName is where a deal is, or how it ended.
export function StageName({ deal: d, stages }: { deal: Deal; stages: Stage[] }) {
  const reason = useReason();
  if (d.status === "won")
    return (
      <span className="tag won">
        <Trans>Won</Trans>
      </span>
    );
  if (d.status === "lost")
    return (
      <span className="tag lost" title={reason(d.reason)}>
        <Trans>Lost</Trans>
      </span>
    );
  return <span className="tag">{stages.find((s) => s.id === d.stage)?.name}</span>;
}

function DealList({ owner, version }: { owner: string; version: number }) {
  const { t } = useLingui();
  const f = useFormat();
  const { name } = useMembers();
  const [query, set] = useQuery();
  const to = useOpen();
  const status = (query.get("status") ?? "open") as NonNullable<DealFilter["status"]> | "all";
  const offset = Number(query.get("from")) || 0;
  const { data: setup } = useLoad(api.setup);
  const { data, error, reload } = useLoad(() => api.deals({ owner, status: status === "all" ? undefined : status }, offset), `${owner} ${status} ${offset} ${version}`);
  useLive(TOPIC, () => void reload());
  return (
    <>
      <div className="toolbar">
        <Choice
          label={t`Which`}
          value={status}
          options={[
            ["open", t({ message: "Open", context: "several deals" })],
            ["won", t({ message: "Won", context: "several deals" })],
            ["lost", t({ message: "Lost", context: "several deals" })],
            ["all", t`All`],
          ]}
          onChange={(v) => set({ status: v === "open" ? "" : v, from: "" })}
        />
      </div>
      <Failure>{error}</Failure>
      {data?.total === 0 && <Empty title={<Trans>No deals here</Trans>} />}
      {data && data.total > 0 && (
        <>
          <table className="tbl">
            <thead>
              <tr>
                <th>
                  <Trans>Deal</Trans>
                </th>
                <th className="desk-only">
                  <Trans>Customer</Trans>
                </th>
                <th>
                  <Trans>Stage</Trans>
                </th>
                <th className="r">
                  <Trans>Value</Trans>
                </th>
                <th className="desk-only">
                  <Trans>Expected close</Trans>
                </th>
                <th className="desk-only">
                  <Trans>Responsible</Trans>
                </th>
              </tr>
            </thead>
            <tbody>
              {data.deals.map((d) => (
                <tr key={d.id} onClick={(e) => !(e.target as HTMLElement).closest("a") && go(to(d.id))} className="click">
                  <td>
                    <a className="row-link" href={link(to(d.id))}>
                      {d.name}
                    </a>
                  </td>
                  <td className="desk-only">{d.customerName}</td>
                  <td>
                    <StageName deal={d} stages={setup?.stages ?? []} />
                  </td>
                  <td className="r num nowrap">{f.money(d.value, d.currency)}</td>
                  <td className="desk-only nowrap">{d.closes && f.shortDate(d.closes)}</td>
                  <td className="desk-only">
                    <span className="who">
                      <Avatar id={d.owner} name={name(d.owner)} />
                      {name(d.owner)}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {data.total > PAGE && (
            <div className="pages">
              <span>
                <Trans>
                  {f.number(offset + 1)}–{f.number(Math.min(offset + PAGE, data.total))} of {f.number(data.total)}
                </Trans>
              </span>
              <button type="button" className="btn" disabled={offset === 0} onClick={() => set({ from: offset > PAGE ? String(offset - PAGE) : "" })}>
                <Trans>Previous</Trans>
              </button>
              <button type="button" className="btn" disabled={offset + PAGE >= data.total} onClick={() => set({ from: String(offset + PAGE) })}>
                <Trans>Next</Trans>
              </button>
            </div>
          )}
        </>
      )}
    </>
  );
}
